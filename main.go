// Command vda5050-check checks VDA 5050 messages against the official JSON
// schemas and the protocol rules a schema cannot express.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/amrony-lab/vda5050-check/check"
)

const usage = `vda5050-check checks VDA 5050 messages (orders, states, instant actions, ...).

Usage:
  vda5050-check [flags] [file ...]      check files; "-" or none reads stdin
  vda5050-check watch [flags] BROKER    check live MQTT traffic
  vda5050-check versions                list the protocol versions and topics

A file (or stdin) holds one or more JSON messages, one per line (JSON lines)
or pretty-printed one after another. Messages in one file are checked in
order as a stream, so the rules across messages apply too (headerId counting
up, order updates).

Flags:
`

type out struct {
	json, quiet, strict bool
	errs, warns, msgs   int
	w                   io.Writer
}

func (o *out) report(r check.Result) {
	o.msgs++
	o.errs += r.Errors()
	o.warns += r.Warnings()
	if o.json {
		_ = json.NewEncoder(o.w).Encode(r)
		return
	}
	if len(r.Findings) == 0 {
		if !o.quiet {
			fmt.Fprintf(o.w, "ok      %s (%s %s)\n", r.Source, r.Topic, r.Version)
		}
		return
	}
	what := ""
	if r.Topic != "" {
		what = fmt.Sprintf(" (%s %s)", r.Topic, r.Version)
	}
	fmt.Fprintf(o.w, "%s%s: %d error(s), %d warning(s)\n", r.Source, what, r.Errors(), r.Warnings())
	for _, f := range r.Findings {
		fmt.Fprintf(o.w, "  %s\n", f)
	}
}

func (o *out) exitCode() int {
	if o.errs > 0 || (o.strict && o.warns > 0) {
		return 1
	}
	return 0
}

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "versions":
			for _, v := range check.Versions() {
				fmt.Fprintf(stdout, "%s  %s\n", v, strings.Join(check.Topics(v), ", "))
			}
			return 0
		case "watch":
			return runWatch(args[1:], stdout, stderr)
		}
	}
	fset := flag.NewFlagSet("vda5050-check", flag.ContinueOnError)
	fset.SetOutput(stderr)
	o, opts := commonFlags(fset)
	fset.Usage = func() { fmt.Fprint(stderr, usage); fset.PrintDefaults() }
	if err := fset.Parse(args); err != nil {
		return 2
	}
	o.w = stdout
	files := fset.Args()
	if len(files) == 0 {
		files = []string{"-"}
	}
	for _, f := range files {
		// Each file is its own stream: rules across messages apply within a file.
		if err := checkFile(check.New(*opts), o, f, stdin); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	if !o.json {
		fmt.Fprintf(stdout, "\n%d message(s), %d error(s), %d warning(s)\n", o.msgs, o.errs, o.warns)
	}
	return o.exitCode()
}

func commonFlags(fset *flag.FlagSet) (*out, *check.Options) {
	o := &out{}
	opts := &check.Options{}
	fset.StringVar(&opts.Topic, "topic", "", "message topic (order, instantActions, state, visualization, connection, factsheet, responses, zoneSet); detected when empty")
	fset.StringVar(&opts.Version, "version", "", "protocol version (2.0, 2.1, 3.0); read from each message when empty")
	fset.BoolVar(&o.json, "json", false, "print one JSON result per message")
	fset.BoolVar(&o.quiet, "quiet", false, "print only messages with findings")
	fset.BoolVar(&o.strict, "strict", false, "exit 1 on warnings too")
	return o, opts
}

func checkFile(c *check.Checker, o *out, name string, stdin io.Reader) error {
	var r io.Reader = stdin
	label := "stdin"
	if name != "-" {
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		r, label = f, name
	}
	// A file holds one or more JSON messages, one per line or pretty-printed
	// one after another; each is checked in order as it is read.
	dec := json.NewDecoder(bufio.NewReaderSize(r, 1<<20))
	for n := 1; ; n++ {
		src := label
		if n > 1 {
			src = fmt.Sprintf("%s#%d", label, n)
		}
		var m json.RawMessage
		if err := dec.Decode(&m); err == io.EOF {
			break
		} else if err != nil {
			o.report(check.Result{Source: src, Findings: []check.Finding{{
				Level: check.Error, Rule: "json", Path: "/", Message: "not valid JSON: " + err.Error(),
			}}})
			break
		}
		o.report(c.Check(src, m, ""))
	}
	return nil
}
