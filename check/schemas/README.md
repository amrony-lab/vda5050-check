# Official VDA 5050 JSON schemas

Copied from [github.com/VDA5050/VDA5050](https://github.com/VDA5050/VDA5050)
(MIT licence, see `LICENSE-VDA5050.txt`), `json_schemas/*.schema` renamed to
`*.json`:

| Folder | Branch | Commit |
| --- | --- | --- |
| `2.0` | `release/2.0.0` | `9c45639c1559` |
| `2.1` | `release/2.1.0` | `907c183774e3` |
| `3.0` | `release/3.0.1` | `903a7ef7962d` |

The release branches carry fixes made after each version's tag, so they are
used rather than the tags.

One change from upstream: `2.0/state.json` has a trailing comma in the
`required` list of a trajectory control point (`"x", "y",`), which is not
valid JSON. It is removed here; nothing else differs.
