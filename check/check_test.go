package check

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func load(t *testing.T, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile("../examples/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func run(t *testing.T, c *Checker, m map[string]any) Result {
	t.Helper()
	b, _ := json.Marshal(m)
	return c.Check("test", b, "")
}

func rules(r Result) string {
	var s []string
	for _, f := range r.Findings {
		s = append(s, string(f.Level)+":"+f.Rule+"@"+f.Path)
	}
	return strings.Join(s, " ")
}

func TestValidExamplesPass(t *testing.T) {
	for _, name := range []string{"order-2.1-ok.json", "order-3.0-ok.json", "zoneset-3.0-ok.json"} {
		r := run(t, New(Options{}), load(t, name))
		if len(r.Findings) != 0 {
			t.Errorf("%s: want no findings, got %s", name, rules(r))
		}
	}
}

func TestEveryEmbeddedSchemaCompiles(t *testing.T) {
	for _, v := range Versions() {
		for _, topic := range Topics(v) {
			for _, closed := range []bool{false, true} {
				if _, err := schemaFor(v, topic, closed); err != nil {
					t.Errorf("%s %s closed=%v: %v", v, topic, closed, err)
				}
			}
		}
	}
	if got := strings.Join(Versions(), ","); got != "2.0,2.1,3.0" {
		t.Errorf("versions %s", got)
	}
}

func TestDetectTopicAndVersion(t *testing.T) {
	r := run(t, New(Options{}), load(t, "order-3.0-ok.json"))
	if r.Topic != "order" || r.Version != "3.0" {
		t.Fatalf("got %s %s", r.Topic, r.Version)
	}
	m := load(t, "order-2.1-ok.json")
	m["version"] = "two"
	if r := run(t, New(Options{}), m); !strings.Contains(rules(r), "error:version") {
		t.Errorf("want a version error, got %s", rules(r))
	}
	if r := run(t, New(Options{Version: "2.0"}), m); r.Version != "2.0" || r.Errors() != 0 {
		t.Errorf("--version should win: %s %s", r.Version, rules(r))
	}
	if r := run(t, New(Options{}), map[string]any{"foo": 1, "version": "2.1.0"}); !strings.Contains(rules(r), "error:topic") {
		t.Errorf("want a topic error, got %s", rules(r))
	}
	if r := run(t, New(Options{Version: "9.9"}), load(t, "order-2.1-ok.json")); !strings.Contains(rules(r), "error:schema") {
		t.Errorf("unknown version should be a schema error, got %s", rules(r))
	}
}

func TestOrderRules(t *testing.T) {
	cases := []struct {
		name string
		edit func(m map[string]any)
		want string
	}{
		{"odd node sequenceId", func(m map[string]any) { node(m, 1)["sequenceId"] = 3 }, "error:order.sequenceId@/nodes/1/sequenceId"},
		{"skipped node sequenceId", func(m map[string]any) { node(m, 2)["sequenceId"] = 6 }, "error:order.sequenceId@/nodes/2/sequenceId"},
		{"even edge sequenceId", func(m map[string]any) { edge(m, 0)["sequenceId"] = 2 }, "error:order.sequenceId@/edges/0/sequenceId"},
		{"edge out of place", func(m map[string]any) { edge(m, 1)["sequenceId"] = 5 }, "error:order.sequenceId@/edges/1/sequenceId"},
		{"wrong start node", func(m map[string]any) { edge(m, 0)["startNodeId"] = "x" }, "error:order.edgeNodes@/edges/0/startNodeId"},
		{"wrong end node", func(m map[string]any) { edge(m, 1)["endNodeId"] = "x" }, "error:order.edgeNodes@/edges/1/endNodeId"},
		{"missing edge", func(m map[string]any) { m["edges"] = m["edges"].([]any)[:1] }, "error:order.shape@/edges"},
		{"no nodes", func(m map[string]any) { m["nodes"] = []any{}; m["edges"] = []any{} }, "error:order.nodes@/nodes"},
		{"released after horizon", func(m map[string]any) {
			node(m, 1)["released"] = false
			edge(m, 0)["released"] = false
			node(m, 2)["released"] = true
		}, "error:order.base@/nodes/2/released"},
		{"released edge into horizon", func(m map[string]any) { edge(m, 1)["released"] = true }, "error:order.base@/edges/1/released"},
		{"unreleased edge inside base", func(m map[string]any) { edge(m, 0)["released"] = false }, "error:order.base@/edges/0/released"},
		{"no base", func(m map[string]any) {
			for i := 0; i < 2; i++ {
				node(m, i)["released"] = false
			}
			edge(m, 0)["released"] = false
		}, "warning:order.base@/nodes/0/released"},
		{"repeated actionId", func(m map[string]any) {
			edge(m, 0)["actions"] = []any{map[string]any{"actionId": "pick-1", "actionType": "beep", "blockingType": "NONE"}}
		}, "error:action.uniqueId@/edges/0/actions/0/actionId"},
		{"typo field", func(m map[string]any) { node(m, 0)["nodeID"] = "x" }, "warning:schema.unknownField@/nodes/0"},
		{"bad timestamp", func(m map[string]any) { m["timestamp"] = "yesterday" }, "error:schema@/timestamp"},
		{"bad blockingType", func(m map[string]any) {
			node(m, 1)["actions"].([]any)[0].(map[string]any)["blockingType"] = "SINGLE"
		}, "error:schema@/nodes/1/actions/0/blockingType"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := load(t, "order-2.1-ok.json")
			tc.edit(m)
			r := run(t, New(Options{}), m)
			got := rules(r)
			if !strings.Contains(" "+got+" ", " "+tc.want+" ") {
				t.Errorf("want %s, got %s", tc.want, got)
			}
		})
	}
}

func TestSingleBlockingIsValidIn30(t *testing.T) {
	m := load(t, "order-3.0-ok.json")
	node(m, 0)["actions"] = []any{map[string]any{"actionId": "a", "actionType": "beep", "blockingType": "SINGLE"}}
	if r := run(t, New(Options{}), m); len(r.Findings) != 0 {
		t.Errorf("SINGLE is a 3.0 blocking type: %s", rules(r))
	}
}

func TestOldFieldsWarnAgainst30(t *testing.T) {
	r := run(t, New(Options{Version: "3.0"}), load(t, "order-2.1-ok.json"))
	if r.Errors() != 0 || !strings.Contains(rules(r), "warning:schema.unknownField@/edges/0") {
		t.Errorf("got %s", rules(r))
	}
}

func TestZoneSetConditionalFields(t *testing.T) {
	m := load(t, "zoneset-3.0-ok.json")
	zone := m["zoneSet"].(map[string]any)["zones"].([]any)[0].(map[string]any)
	delete(zone, "maximumSpeed")
	zone["maxSpeed"] = 0.8
	got := rules(run(t, New(Options{}), m))
	for _, want := range []string{"error:schema@/zoneSet/zones/0", "warning:schema.unknownField@/zoneSet/zones/0"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %s in %s", want, got)
		}
	}
}

func TestStreamRules(t *testing.T) {
	c := New(Options{})
	m := load(t, "order-2.1-ok.json")
	if r := run(t, c, m); len(r.Findings) != 0 {
		t.Fatal(rules(r))
	}

	// The same message again: headerId must count up.
	if got := rules(run(t, c, m)); !strings.Contains(got, "error:stream.headerId") {
		t.Errorf("repeat headerId: %s", got)
	}

	// A good update: starts at the last base node and releases the rest.
	u := load(t, "order-2.1-ok.json")
	u["headerId"], u["orderUpdateId"] = 2, 1
	u["nodes"] = u["nodes"].([]any)[1:]
	u["edges"] = u["edges"].([]any)[1:]
	node(u, 0)["actions"] = []any{}
	node(u, 1)["released"] = true
	edge(u, 0)["released"] = true
	if r := run(t, c, u); len(r.Findings) != 0 {
		t.Errorf("good update: %s", rules(r))
	}

	// Same update id, different content.
	u["headerId"] = 3
	node(u, 1)["nodeId"] = "elsewhere"
	edge(u, 0)["endNodeId"] = "elsewhere"
	if got := rules(run(t, c, u)); !strings.Contains(got, "error:stream.orderUpdateId") {
		t.Errorf("changed resend: %s", got)
	}

	// Same update id, same content (a resend) is fine.
	u["headerId"] = 4
	if r := run(t, c, u); len(r.Findings) != 0 {
		t.Errorf("plain resend: %s", rules(r))
	}

	// Next update does not start where the base ended; headerId skips.
	u["headerId"], u["orderUpdateId"] = 9, 2
	node(u, 0)["nodeId"] = "dock"
	edge(u, 0)["startNodeId"] = "dock"
	got := rules(run(t, c, u))
	for _, want := range []string{"warning:stream.headerId", "error:stream.orderStitch"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %s in %s", want, got)
		}
	}

	// Lower update id.
	u["headerId"], u["orderUpdateId"] = 10, 0
	if got := rules(run(t, c, u)); !strings.Contains(got, "error:stream.orderUpdateId") {
		t.Errorf("lower update id: %s", got)
	}

	// Another robot's messages are a stream of their own.
	other := load(t, "order-2.1-ok.json")
	other["serialNumber"] = "amr-02"
	if r := run(t, c, other); len(r.Findings) != 0 {
		t.Errorf("other robot: %s", rules(r))
	}
}

func TestStateAndInstantActions(t *testing.T) {
	ia := map[string]any{
		"headerId": 1, "timestamp": "2026-12-16T10:00:00.00Z", "version": "2.1.0",
		"manufacturer": "acme", "serialNumber": "amr-01",
		"actions": []any{
			map[string]any{"actionId": "a", "actionType": "pause", "blockingType": "HARD"},
			map[string]any{"actionId": "a", "actionType": "resume", "blockingType": "HARD"},
		},
	}
	r := run(t, New(Options{}), ia)
	if r.Topic != "instantActions" || !strings.Contains(rules(r), "error:action.uniqueId@/actions/1/actionId") {
		t.Errorf("instant actions: %s %s", r.Topic, rules(r))
	}

	st := map[string]any{"lastNodeSequenceId": 3, "operatingMode": "AUTOMATIC",
		"nodeStates": []any{map[string]any{"nodeId": "n", "sequenceId": 5}},
		"edgeStates": []any{map[string]any{"edgeId": "e", "sequenceId": 4}}}
	got := rules(run(t, New(Options{Version: "2.1"}), st))
	for _, want := range []string{"error:state.sequenceId@/lastNodeSequenceId", "error:state.sequenceId@/nodeStates/0/sequenceId", "error:state.sequenceId@/edgeStates/0/sequenceId"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %s in %s", want, got)
		}
	}
}

func TestTopicFromMQTT(t *testing.T) {
	for in, want := range map[string]string{
		"uagv/v2/acme/amr-01/order":          "order",
		"uagv/v2/acme/amr-01/instantActions": "instantActions",
		"uagv/v3/acme/amr-01/zoneSet":        "zoneSet",
		"uagv/v2/acme/amr-01/other":          "",
	} {
		if got := TopicFromMQTT(in); got != want {
			t.Errorf("%s: got %q want %q", in, got, want)
		}
	}
}

func node(m map[string]any, i int) map[string]any { return m["nodes"].([]any)[i].(map[string]any) }
func edge(m map[string]any, i int) map[string]any { return m["edges"].([]any)[i].(map[string]any) }

func TestCheckMQTTMatchesTopic(t *testing.T) {
	b, _ := os.ReadFile("../examples/order-2.1-ok.json")
	if r := New(Options{}).CheckMQTT("uagv/v2/acme/amr-01/order", b); len(r.Findings) != 0 || r.Topic != "order" {
		t.Errorf("matching topic: %s", rules(r))
	}
	got := rules(New(Options{}).CheckMQTT("uagv/v3/other/amr-09/order", b))
	for _, want := range []string{"error:mqtt.topic@/manufacturer", "error:mqtt.topic@/serialNumber", "error:mqtt.topic@/version"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %s in %s", want, got)
		}
	}
}
