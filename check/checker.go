package check

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// Options fix what the message itself cannot say. Empty means detect.
type Options struct {
	Topic   string // order, instantActions, state, ...
	Version string // "2.0", "2.1" or "3.0"
}

// Checker checks messages one by one. It remembers what earlier messages
// said, so a stream of messages also gets the rules that span messages:
// headerId counting up per topic and robot, and order updates.
type Checker struct {
	opts    Options
	headers map[string]int
	orders  map[string]orderSeen
}

type orderSeen struct {
	updateID int
	raw      map[string]any
	lastBase element
	hasBase  bool
}

// New returns a Checker.
func New(opts Options) *Checker {
	return &Checker{opts: opts, headers: map[string]int{}, orders: map[string]orderSeen{}}
}

// Check checks one message. topicHint (from a file name or MQTT topic) is
// used when Options.Topic is empty; it may be empty too.
func (c *Checker) Check(source string, data []byte, topicHint string) Result {
	r := Result{Source: source, Findings: []Finding{}}
	fail := func(rule, msg string) Result {
		r.Findings = append(r.Findings, Finding{Level: Error, Rule: rule, Path: "/", Message: msg})
		return r
	}
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&m); err != nil {
		return fail("json", "not a JSON object: "+err.Error())
	}
	if dec.More() {
		return fail("json", "more than one JSON value; use one message per line (JSON lines)")
	}

	r.Topic = c.opts.Topic
	if r.Topic == "" {
		r.Topic = topicHint
	}
	if r.Topic == "" {
		t, err := detectTopic(m)
		if err != nil {
			return fail("topic", err.Error())
		}
		r.Topic = t
	}

	r.Version = c.opts.Version
	if r.Version == "" {
		v, _ := m["version"].(string)
		mm, ok := majorMinor(v)
		if !ok {
			return fail("version", fmt.Sprintf("cannot read the protocol version from %q; pass --version", v))
		}
		r.Version = mm
	}

	// The schemas' own "format" checks expect the generic JSON decoding.
	doc, err := decodeAny(data)
	if err != nil {
		return fail("json", err.Error())
	}
	fs, err := validateSchema(r.Version, r.Topic, doc)
	if err != nil {
		return fail("schema", err.Error())
	}
	r.Findings = append(r.Findings, fs...)
	r.Findings = append(r.Findings, ruleFindings(r.Topic, m)...)
	r.Findings = append(r.Findings, c.streamRules(r.Topic, m)...)
	return r
}

func decodeAny(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	err := dec.Decode(&v)
	return v, err
}

func (c *Checker) streamRules(topic string, m map[string]any) []Finding {
	var out []Finding
	man, _ := m["manufacturer"].(string)
	sn, _ := m["serialNumber"].(string)
	robot := man + "/" + sn

	if h, ok := m["headerId"].(float64); ok {
		key := robot + "/" + topic
		if prev, seen := c.headers[key]; seen {
			switch {
			case int(h) <= prev:
				out = append(out, Finding{Level: Error, Rule: "stream.headerId", Path: "/headerId",
					Message: fmt.Sprintf("headerId %d does not count up from the previous %s message's %d", int(h), topic, prev)})
			case int(h) > prev+1:
				out = append(out, Finding{Level: Warning, Rule: "stream.headerId", Path: "/headerId",
					Message: fmt.Sprintf("headerId jumped from %d to %d: %d %s messages missing or not sent", prev, int(h), int(h)-prev-1, topic)})
			}
		}
		c.headers[key] = int(h)
	}

	if topic != "order" {
		return out
	}
	orderID, _ := m["orderId"].(string)
	upd, ok := m["orderUpdateId"].(float64)
	if !ok || orderID == "" {
		return out
	}
	nodes := elements(m["nodes"], "nodeId")
	cur := orderSeen{updateID: int(upd), raw: m}
	for _, n := range nodes {
		if n.released {
			cur.lastBase, cur.hasBase = n, true
		}
	}
	key := robot + "/" + orderID
	prev, seen := c.orders[key]
	c.orders[key] = cur
	if !seen {
		return out
	}
	switch {
	case cur.updateID < prev.updateID:
		out = append(out, Finding{Level: Error, Rule: "stream.orderUpdateId", Path: "/orderUpdateId",
			Message: fmt.Sprintf("orderUpdateId %d is lower than the %d already sent; a robot rejects it", cur.updateID, prev.updateID)})
	case cur.updateID == prev.updateID:
		if !sameOrder(prev.raw, m) {
			out = append(out, Finding{Level: Error, Rule: "stream.orderUpdateId", Path: "/orderUpdateId",
				Message: fmt.Sprintf("orderUpdateId %d was already sent with different content; a changed order needs a new orderUpdateId", cur.updateID)})
		}
	default:
		// An update continues from the last node of the previous base.
		if prev.hasBase && len(nodes) > 0 {
			first := nodes[0]
			if first.id != prev.lastBase.id || first.seq != prev.lastBase.seq {
				out = append(out, Finding{Level: Error, Rule: "stream.orderStitch", Path: "/nodes/0",
					Message: fmt.Sprintf("an order update must start at the last base node of the previous update (%q, sequenceId %d), found %q, sequenceId %d",
						prev.lastBase.id, prev.lastBase.seq, first.id, first.seq)})
			}
		}
	}
	return out
}

// sameOrder compares two order messages without the fields that change on
// a resend.
func sameOrder(a, b map[string]any) bool {
	strip := func(m map[string]any) map[string]any {
		c := make(map[string]any, len(m))
		for k, v := range m {
			if k != "headerId" && k != "timestamp" {
				c[k] = v
			}
		}
		return c
	}
	return reflect.DeepEqual(strip(a), strip(b))
}

// CheckMQTT checks a message received on an MQTT topic such as
// "uagv/v2/acme/amr-01/order": the topic names the message type, and its
// manufacturer, serial number and major version must match the payload's.
func (c *Checker) CheckMQTT(topic string, payload []byte) Result {
	r := c.Check(topic, payload, TopicFromMQTT(topic))
	parts := strings.Split(topic, "/")
	if len(parts) < 5 {
		return r
	}
	parts = parts[len(parts)-5:] // interfaceName/majorVersion/manufacturer/serialNumber/topic
	var m map[string]any
	if json.Unmarshal(payload, &m) != nil {
		return r
	}
	for _, f := range []struct{ key, want string }{{"manufacturer", parts[2]}, {"serialNumber", parts[3]}} {
		if got, ok := m[f.key].(string); ok && got != f.want {
			r.Findings = append(r.Findings, Finding{Level: Error, Rule: "mqtt.topic", Path: "/" + f.key,
				Message: fmt.Sprintf("%s %q does not match %q in the MQTT topic", f.key, got, f.want)})
		}
	}
	if v, ok := m["version"].(string); ok {
		if mm, ok := majorMinor(v); ok && "v"+strings.Split(mm, ".")[0] != parts[1] {
			r.Findings = append(r.Findings, Finding{Level: Error, Rule: "mqtt.topic", Path: "/version",
				Message: fmt.Sprintf("version %q does not match major version %q in the MQTT topic", v, parts[1])})
		}
	}
	return r
}
