package main

import (
	"bytes"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestWatchChecksLiveMessages(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	srv := mochi.New(nil)
	_ = srv.AddHook(new(auth.AllowHook), nil)
	if err := srv.AddListener(listeners.NewTCP(listeners.Config{ID: "t", Address: addr})); err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()
	defer srv.Close()

	var out, errb syncBuf
	stop, ready := make(chan struct{}), make(chan struct{})
	done := make(chan int)
	go func() { done <- watch([]string{"--quiet", "tcp://" + addr}, &out, &errb, stop, ready) }()
	select {
	case <-ready:
	case code := <-done:
		t.Fatalf("watch exited %d: %s", code, errb.String())
	case <-time.After(10 * time.Second):
		t.Fatal("watch did not subscribe")
	}

	pub := mqtt.NewClient(mqtt.NewClientOptions().AddBroker("tcp://" + addr).SetClientID("pub"))
	if tok := pub.Connect(); tok.Wait() && tok.Error() != nil {
		t.Fatal(tok.Error())
	}
	defer pub.Disconnect(100)
	good, _ := os.ReadFile("examples/order-2.1-ok.json")
	bad, _ := os.ReadFile("examples/order-2.1-broken.json")
	for _, m := range []struct {
		topic string
		body  []byte
	}{
		{"uagv/v2/acme/amr-01/order", good},
		{"uagv/v2/acme/amr-01/order", good}, // a resend: headerId must count up
		{"uagv/v2/acme/amr-02/order", bad},
		{"uagv/v2/acme/amr-01/somethingElse", bad},
	} {
		pub.Publish(m.topic, 1, false, m.body).Wait()
	}

	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(out.String(), "amr-02/order") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	close(stop)
	code := <-done
	got := out.String()
	if code != 1 || !strings.Contains(got, `serialNumber "amr-01" does not match "amr-02" in the MQTT topic`) ||
		!strings.Contains(got, "stream.headerId") ||
		strings.Contains(got, "somethingElse") || !strings.Contains(got, "3 message(s)") {
		t.Errorf("exit %d\n%s\n%s", code, got, errb.String())
	}
}
