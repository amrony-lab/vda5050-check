package check

import (
	"fmt"
	"math"
)

// The rules below are the ones the VDA 5050 text states and the JSON schema
// cannot express. Each names the section of the standard it comes from.

func ruleFindings(topic string, m map[string]any) []Finding {
	switch topic {
	case "order":
		return orderRules(m)
	case "instantActions":
		return uniqueActionIDs(m["actions"], "/actions", nil)
	case "state":
		return stateRules(m)
	}
	return nil
}

type element struct {
	id       string
	seq      int
	released bool
	raw      map[string]any
}

func elements(v any, idKey string) []element {
	arr, _ := v.([]any)
	out := make([]element, 0, len(arr))
	for _, x := range arr {
		o, _ := x.(map[string]any)
		e := element{raw: o, seq: -1}
		e.id, _ = o[idKey].(string)
		if n, ok := o["sequenceId"].(float64); ok && n == math.Trunc(n) {
			e.seq = int(n)
		}
		e.released, _ = o["released"].(bool)
		out = append(out, e)
	}
	return out
}

func orderRules(m map[string]any) []Finding {
	var out []Finding
	add := func(l Level, rule, path, format string, a ...any) {
		out = append(out, Finding{Level: l, Rule: rule, Path: path, Message: fmt.Sprintf(format, a...)})
	}
	nodes := elements(m["nodes"], "nodeId")
	edges := elements(m["edges"], "edgeId")
	if len(nodes) == 0 {
		add(Error, "order.nodes", "/nodes", "an order needs at least one node")
		return out
	}
	if len(edges) != len(nodes)-1 {
		add(Error, "order.shape", "/edges", "%d nodes need %d edges, found %d (nodes and edges alternate)", len(nodes), len(nodes)-1, len(edges))
	}

	// Sequence ids: nodes even, edges odd, one graph n0 e1 n2 e3 ...
	for i, n := range nodes {
		p := fmt.Sprintf("/nodes/%d/sequenceId", i)
		if n.seq < 0 {
			continue // the schema reports it
		}
		if n.seq%2 != 0 {
			add(Error, "order.sequenceId", p, "node sequenceId %d must be even", n.seq)
		} else if want := nodes[0].seq + 2*i; i > 0 && nodes[0].seq >= 0 && n.seq != want {
			add(Error, "order.sequenceId", p, "node sequenceId %d should be %d (nodes count up by 2 from the first)", n.seq, want)
		}
	}
	for i, e := range edges {
		p := fmt.Sprintf("/edges/%d", i)
		if e.seq >= 0 && e.seq%2 != 1 {
			add(Error, "order.sequenceId", p+"/sequenceId", "edge sequenceId %d must be odd", e.seq)
		}
		if i+1 >= len(nodes) {
			continue
		}
		from, to := nodes[i], nodes[i+1]
		if e.seq >= 0 && e.seq%2 == 1 && from.seq >= 0 && from.seq%2 == 0 && e.seq != from.seq+1 {
			add(Error, "order.sequenceId", p+"/sequenceId", "edge sequenceId %d should be %d, between its nodes", e.seq, from.seq+1)
		}
		if s, ok := e.raw["startNodeId"].(string); ok && s != from.id {
			add(Error, "order.edgeNodes", p+"/startNodeId", "startNodeId %q, but the node before it is %q", s, from.id)
		}
		if s, ok := e.raw["endNodeId"].(string); ok && s != to.id {
			add(Error, "order.edgeNodes", p+"/endNodeId", "endNodeId %q, but the node after it is %q", s, to.id)
		}
	}

	// Base and horizon: released elements first, then unreleased ones.
	// The base ends on a node, and an order with any base starts with one.
	if !nodes[0].released {
		add(Warning, "order.base", "/nodes/0/released", "the first node is not released, so the order has no base and the robot will not move")
	}
	seenHorizon := false
	for i := range nodes {
		if !nodes[i].released {
			seenHorizon = true
		} else if seenHorizon {
			add(Error, "order.base", fmt.Sprintf("/nodes/%d/released", i), "released node after an unreleased one (the base must come before the horizon)")
		}
		if i < len(edges) && i+1 < len(nodes) {
			e := edges[i]
			want := nodes[i].released && nodes[i+1].released
			if e.released != want {
				if e.released {
					add(Error, "order.base", fmt.Sprintf("/edges/%d/released", i), "edge is released but leads to an unreleased node (the base must end on a node)")
				} else {
					add(Error, "order.base", fmt.Sprintf("/edges/%d/released", i), "edge between two released nodes must be released")
				}
			}
		}
	}

	// Action ids are unique across the whole order.
	seen := map[string]string{}
	for i, n := range nodes {
		out = append(out, uniqueActionIDs(n.raw["actions"], fmt.Sprintf("/nodes/%d/actions", i), seen)...)
	}
	for i, e := range edges {
		out = append(out, uniqueActionIDs(e.raw["actions"], fmt.Sprintf("/edges/%d/actions", i), seen)...)
	}
	return out
}

// uniqueActionIDs reports a repeated actionId. seen carries ids across calls.
func uniqueActionIDs(v any, base string, seen map[string]string) []Finding {
	if seen == nil {
		seen = map[string]string{}
	}
	arr, _ := v.([]any)
	var out []Finding
	for i, x := range arr {
		o, _ := x.(map[string]any)
		id, ok := o["actionId"].(string)
		if !ok {
			continue
		}
		p := fmt.Sprintf("%s/%d/actionId", base, i)
		if first, dup := seen[id]; dup {
			out = append(out, Finding{Level: Error, Rule: "action.uniqueId", Path: p, Message: fmt.Sprintf("actionId %q is also used at %s", id, first)})
			continue
		}
		seen[id] = p
	}
	return out
}

func stateRules(m map[string]any) []Finding {
	var out []Finding
	if n, ok := m["lastNodeSequenceId"].(float64); ok && int(n)%2 != 0 {
		out = append(out, Finding{Level: Error, Rule: "state.sequenceId", Path: "/lastNodeSequenceId", Message: fmt.Sprintf("lastNodeSequenceId %v must be even (a node)", n)})
	}
	for i, n := range elements(m["nodeStates"], "nodeId") {
		if n.seq >= 0 && n.seq%2 != 0 {
			out = append(out, Finding{Level: Error, Rule: "state.sequenceId", Path: fmt.Sprintf("/nodeStates/%d/sequenceId", i), Message: fmt.Sprintf("node sequenceId %d must be even", n.seq)})
		}
	}
	for i, e := range elements(m["edgeStates"], "edgeId") {
		if e.seq >= 0 && e.seq%2 != 1 {
			out = append(out, Finding{Level: Error, Rule: "state.sequenceId", Path: fmt.Sprintf("/edgeStates/%d/sequenceId", i), Message: fmt.Sprintf("edge sequenceId %d must be odd", e.seq)})
		}
	}
	out = append(out, uniqueActionIDs(m["actionStates"], "/actionStates", nil)...)
	return out
}
