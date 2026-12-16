package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/amrony-lab/vda5050-check/check"
)

func runWatch(args []string, stdout, stderr io.Writer) int {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)
	stop := make(chan struct{})
	go func() { <-sig; close(stop) }()
	return watch(args, stdout, stderr, stop, nil)
}

// watch runs until stop closes. ready, when set, is closed once subscribed.
func watch(args []string, stdout, stderr io.Writer, stop <-chan struct{}, ready chan<- struct{}) int {
	fset := flag.NewFlagSet("vda5050-check watch", flag.ContinueOnError)
	fset.SetOutput(stderr)
	o, opts := commonFlags(fset)
	filter := fset.String("subscribe", "+/+/+/+/+", "MQTT topic filter; VDA 5050 topics are interfaceName/majorVersion/manufacturer/serialNumber/topic")
	user := fset.String("username", "", "MQTT username")
	pass := fset.String("password", "", "MQTT password (or set MQTT_PASSWORD)")
	fset.Usage = func() {
		fmt.Fprint(stderr, "Usage: vda5050-check watch [flags] tcp://host:1883\n\nChecks every message on the broker until Ctrl-C. Read-only: it never publishes.\n\nFlags:\n")
		fset.PrintDefaults()
	}
	if err := fset.Parse(args); err != nil {
		return 2
	}
	if fset.NArg() != 1 {
		fset.Usage()
		return 2
	}
	if *pass == "" {
		*pass = os.Getenv("MQTT_PASSWORD")
	}
	o.w = stdout
	c := check.New(*opts)
	var mu sync.Mutex

	co := mqtt.NewClientOptions().
		AddBroker(fset.Arg(0)).
		SetClientID(fmt.Sprintf("vda5050-check-%d", time.Now().UnixNano())).
		SetCleanSession(true).
		SetUsername(*user).
		SetPassword(*pass)
	cl := mqtt.NewClient(co)
	if t := cl.Connect(); t.WaitTimeout(10*time.Second) && t.Error() != nil {
		fmt.Fprintln(stderr, "connect:", t.Error())
		return 2
	} else if !cl.IsConnected() {
		fmt.Fprintln(stderr, "connect: timed out")
		return 2
	}
	defer cl.Disconnect(250)
	t := cl.Subscribe(*filter, 0, func(_ mqtt.Client, msg mqtt.Message) {
		hint := check.TopicFromMQTT(msg.Topic())
		if hint == "" {
			return // not a VDA 5050 topic
		}
		mu.Lock()
		defer mu.Unlock()
		o.report(c.CheckMQTT(msg.Topic(), msg.Payload()))
	})
	if t.Wait() && t.Error() != nil {
		fmt.Fprintln(stderr, "subscribe:", t.Error())
		return 2
	}
	fmt.Fprintf(stderr, "watching %s on %s (Ctrl-C to stop)\n", *filter, fset.Arg(0))
	if ready != nil {
		close(ready)
	}
	<-stop
	mu.Lock()
	defer mu.Unlock()
	if !o.json {
		fmt.Fprintf(stdout, "\n%d message(s), %d error(s), %d warning(s)\n", o.msgs, o.errs, o.warns)
	}
	return o.exitCode()
}
