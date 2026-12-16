package main

import (
	"bytes"
	"strings"
	"testing"
)

func cli(t *testing.T, stdin string, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String() + errb.String()
}

func TestExitCodes(t *testing.T) {
	if code, out := cli(t, "", "examples/order-2.1-ok.json", "examples/order-3.0-ok.json", "examples/zoneset-3.0-ok.json"); code != 0 {
		t.Errorf("valid examples: exit %d\n%s", code, out)
	}
	if code, out := cli(t, "", "examples/order-2.1-broken.json"); code != 1 || !strings.Contains(out, "order.base") {
		t.Errorf("broken example: exit %d\n%s", code, out)
	}
	if code, _ := cli(t, "", "--version", "3.0", "examples/order-2.1-ok.json"); code != 0 {
		t.Errorf("warnings alone should exit 0, got %d", code)
	}
	if code, _ := cli(t, "", "--strict", "--version", "3.0", "examples/order-2.1-ok.json"); code != 1 {
		t.Errorf("--strict should fail on warnings, got %d", code)
	}
	if code, _ := cli(t, "", "no-such-file.json"); code != 2 {
		t.Errorf("missing file: exit %d", code)
	}
	if code, _ := cli(t, "", "--nope"); code != 2 {
		t.Errorf("bad flag: exit %d", code)
	}
}

func TestStreamFromStdin(t *testing.T) {
	code, out := cli(t, "{\"a\":1}\n{bad", "-")
	if code != 1 || !strings.Contains(out, "stdin#2") || !strings.Contains(out, "not valid JSON") {
		t.Errorf("exit %d\n%s", code, out)
	}
	code, out = cli(t, "", "--quiet", "examples/order-stream.jsonl")
	if code != 1 || !strings.Contains(out, "stream.orderStitch") || strings.Contains(out, "ok ") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestJSONOutput(t *testing.T) {
	_, out := cli(t, "", "--json", "examples/order-2.1-ok.json")
	if strings.TrimSpace(out) != `{"source":"examples/order-2.1-ok.json","topic":"order","version":"2.1","findings":[]}` {
		t.Errorf("got %s", out)
	}
}

func TestVersions(t *testing.T) {
	_, out := cli(t, "", "versions")
	if !strings.Contains(out, "3.0  connection, factsheet, instantActions, order, responses, state, visualization, zoneSet") {
		t.Errorf("got %s", out)
	}
}
