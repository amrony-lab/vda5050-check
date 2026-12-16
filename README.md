# vda5050-check

A free command-line checker for [VDA 5050](https://github.com/VDA5050/VDA5050)
messages: orders, instant actions, states, visualization, connection,
factsheet, and the 3.0 responses and zone sets.

It checks each message against the **official JSON schemas** for VDA 5050
2.0, 2.1 and 3.0, and then against the protocol rules a schema cannot
express: sequence ids, how nodes and edges link up, base and horizon, unique
action ids, and, across a stream of messages, `headerId` counting up and
order updates continuing where the last base ended.

Use it while writing a fleet manager or a robot adapter, in CI over recorded
messages, or live against an MQTT broker to see what a robot or fleet
manager is really sending.

```
$ vda5050-check examples/order-2.1-broken.json
examples/order-2.1-broken.json (order 2.1): 7 error(s), 1 warning(s)
  error   schema                 /timestamp                   '16/12/2026 10:00' is not valid date-time: less than 20 characters long
  error   schema                 /edges/1                     missing property 'sequenceId'
  warning schema.unknownField    /edges/1                     not a VDA 5050 2.1 field: sequenceID (typo, or a field from another version?)
  error   order.sequenceId       /nodes/1/sequenceId          node sequenceId 3 must be even
  error   order.edgeNodes        /edges/1/endNodeId           endNodeId "dock", but the node after it is "pack-out"
  error   order.base             /edges/0/released            edge is released but leads to an unreleased node (the base must end on a node)
  error   order.base             /nodes/2/released            released node after an unreleased one (the base must come before the horizon)
  error   action.uniqueId        /nodes/2/actions/0/actionId  actionId "pick-1" is also used at /nodes/1/actions/0/actionId

1 message(s), 7 error(s), 1 warning(s)
```

## Install

With Go 1.25 or later:

```
go install github.com/amrony-lab/vda5050-check@latest
```

Or build from a checkout with `go build .`. The schemas are built into the
binary; it needs no network and no other files.

## Use

```
vda5050-check [flags] [file ...]      check files; "-" or none reads stdin
vda5050-check watch [flags] BROKER    check live MQTT traffic
vda5050-check versions                list the protocol versions and topics
```

A file (or stdin) holds one or more JSON messages, one per line (JSON lines)
or pretty-printed one after another. The messages of one file are checked in
order as one stream, so the rules across messages apply within it; separate
files are separate streams.

The topic (order, state, ...) is worked out from the fields a message
carries, and the version from its `version` field. Override either:

```
vda5050-check --topic order --version 3.0 order.json
```

Checking a 2.x message with `--version 3.0` is a quick way to see what a
migration has to change: fields that 3.0 renamed or dropped show up as
`schema.unknownField` warnings.

| Flag | Meaning |
| --- | --- |
| `--topic` | `order`, `instantActions`, `state`, `visualization`, `connection`, `factsheet`, `responses`, `zoneSet`; detected when empty |
| `--version` | `2.0`, `2.1` or `3.0`; read from each message when empty |
| `--json` | one JSON result per message, for scripts |
| `--quiet` | print only messages with findings |
| `--strict` | exit 1 on warnings too |

Exit codes: `0` no errors, `1` at least one error (or warning with
`--strict`), `2` bad usage or an unreadable file.

### Live, over MQTT

```
vda5050-check watch tcp://localhost:1883
vda5050-check watch --subscribe 'uagv/v2/acme/#' --username me tcp://broker:1883
```

It subscribes (default filter `+/+/+/+/+`, the VDA 5050 topic shape
`interfaceName/majorVersion/manufacturer/serialNumber/topic`), checks every
message until Ctrl-C, and prints a total. It only reads: it never publishes.
Besides the rules above it checks that the manufacturer, serial number and
major version in the payload match the MQTT topic. The password can come
from `MQTT_PASSWORD`.

### In CI

```yaml
- run: go install github.com/amrony-lab/vda5050-check@latest
- run: vda5050-check --quiet testdata/vda5050/*.json
```

## What it checks

| Rule | Level | What |
| --- | --- | --- |
| `schema` | error | the official JSON schema of the message's version and topic, `date-time` formats included |
| `schema.unknownField` | warning | a field the schema does not name; the official schemas allow any extra field, so a typo such as `sequenceID` passes them silently |
| `order.nodes` | error | an order has at least one node |
| `order.shape` | error | one edge fewer than nodes; they alternate |
| `order.sequenceId` | error | nodes even and edges odd, counting up by one through the graph (node 0, edge 1, node 2, ...) |
| `order.edgeNodes` | error | an edge's `startNodeId` and `endNodeId` (2.x) name the nodes around it |
| `order.base` | error | released elements first, then unreleased; the base ends on a node; an edge between two released nodes is released |
| `order.base` | warning | the first node is not released, so the robot has nothing to drive |
| `action.uniqueId` | error | `actionId`s are unique within an order, an instant actions message, and a state's `actionStates` |
| `state.sequenceId` | error | `lastNodeSequenceId` and node states even, edge states odd |
| `stream.headerId` | error / warning | per robot and topic, `headerId` counts up; a jump is a warning (messages lost or not sent) |
| `stream.orderUpdateId` | error | per robot and order, `orderUpdateId` never goes down, and the same one is not resent with different content |
| `stream.orderStitch` | error | an order update starts at the last base node of the previous update (same `nodeId` and `sequenceId`) |
| `mqtt.topic` | error | `watch` only: payload manufacturer, serial number and major version match the topic |

It does not check what only the robot knows (whether a node is on its map,
whether it supports an action type) or timing.

## Schemas

`check/schemas/` holds the official schemas from
[VDA5050/VDA5050](https://github.com/VDA5050/VDA5050), unchanged except for
one invalid trailing comma in the 2.0 state schema; see
`check/schemas/README.md` for the commits and the change.

VDA 5050 is a recommendation of the Verband der Automobilindustrie (VDA) and
VDMA. This project is independent and not endorsed by either.

## Library

The checker is also a Go package:

```go
c := check.New(check.Options{})
r := c.Check("robot-7", payload, "") // or c.CheckMQTT(topic, payload)
for _, f := range r.Findings {
	fmt.Println(f.Level, f.Rule, f.Path, f.Message)
}
```

A `Checker` remembers earlier messages for the stream rules; use one per
stream.

## Licence

MIT, see `LICENSE`. Made by [AMRony](https://amrony.com), mixed-fleet robot
management.
