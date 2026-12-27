# quill-delta for Go

[![CI](https://github.com/Abdulmoueed6Alvi/go-quilldelta/actions/workflows/ci.yml/badge.svg)](https://github.com/Abdulmoueed6Alvi/go-quilldelta/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/Abdulmoueed6Alvi/go-quilldelta.svg)](https://pkg.go.dev/github.com/Abdulmoueed6Alvi/go-quilldelta)

[Quill](https://quilljs.com)'s Delta format for Go. Compose, transform, diff and invert the rich text
changes that Quill editors send, with the same results as
[quill-delta](https://github.com/slab/delta) 5.1.0, the library Quill 2 uses in the browser.

Typical use: a Go backend for a Quill editor that has to apply changes to the stored document, merge
changes from several people typing at once, keep an undo history or find what changed between two
versions.

```go
import quilldelta "github.com/Abdulmoueed6Alvi/go-quilldelta"

doc := new(quilldelta.Delta).
	Insert("Gandalf", quilldelta.Attrs("bold", true)).
	Insert(" the ", nil).
	Insert("Grey", quilldelta.Attrs("color", "#ccc"))
change := new(quilldelta.Delta).Retain(12, nil).Delete(4).Insert("White", quilldelta.Attrs("color", "#fff"))

doc, err := doc.Compose(change)
fmt.Println(doc)
// {"ops":[{"insert":"Gandalf","attributes":{"bold":true}},{"insert":" the "},
//         {"insert":"White","attributes":{"color":"#fff"}}]}
```

- Behaves like **quill-delta 5.1.0**, including its text diff (a port of fast-diff 1.3.0). The test
  suite runs every case through quill-delta itself in Node and through this package and compares the
  results. Before the first release, about 200,000 random calls matched.
- Lengths and positions count UTF-16 code units, as JavaScript does, so an index from the browser (a
  cursor, a selection, a `retain`) means the same in Go. `"😀"` has length 2.
- Reads and writes the same JSON as quill-delta, with `encoding/json` or `FromJSON`.
- Embed changes (`{"retain": {"table": ...}}`, as Quill 2 uses for tables) through `RegisterEmbed`.
- No dependencies. Go 1.21+.

Before this package, the Go modules for Quill deltas were from 2019: they follow the older
quill-delta 4 rules and have no diff, no line iteration and no embed changes.

## Install

```sh
go get github.com/Abdulmoueed6Alvi/go-quilldelta
```

## Working with changes from Quill

In the browser, Quill gives you each change as a Delta:

```js
quill.on("text-change", (delta) => {
  fetch("/changes", { method: "POST", body: JSON.stringify({ version, delta }) });
});
```

On the server, read it with `encoding/json` and apply it to the stored document:

```go
var req struct {
	Version int              `json:"version"`
	Delta   quilldelta.Delta `json:"delta"`
}
if err := json.NewDecoder(r.Body).Decode(&req); err != nil { ... }

doc, err := stored.Compose(&req.Delta)
```

When two people type at once, both changes are made against the same version. `Transform` moves the
later one past the earlier one, so both apply cleanly. With `priority` true, the first change wins ties
(its insert comes first where both inserted at the same place):

```go
alice := new(quilldelta.Delta).Insert("Hi ", nil)          // at the start
bob := new(quilldelta.Delta).Retain(5, nil).Insert("!", nil) // after "Hello"

bobAfterAlice, _ := alice.Transform(bob, true) // {"ops":[{"retain":8},{"insert":"!"}]}
cursor := alice.TransformPosition(5, false)     // 8
```

[examples/collab-server](examples/collab-server/main.go) is a small HTTP server that does this with a
version history, the way operational transformation servers do.

## API

| quill-delta (JavaScript) | Go |
| --- | --- |
| `new Delta(ops)` | `quilldelta.New(ops...)`, `FromJSON(data)`, `FromValue(v)`, `json.Unmarshal` |
| `insert(text, attributes)` | `Insert(text, attrs)`, `InsertEmbed(embed, attrs)` |
| `retain(length, attributes)` | `Retain(length, attrs)`, `RetainEmbed(change, attrs)` |
| `delete(length)`, `push(op)`, `chop()` | `Delete(length)`, `Push(op)`, `Chop()` |
| `compose(other)` | `Compose(other) (*Delta, error)` |
| `transform(other, priority)` | `Transform(other, priority) (*Delta, error)` |
| `transformPosition(index, priority)` | `TransformPosition(index, priority) int` |
| `diff(other, cursor)` | `Diff(other)`, `DiffWithCursor(other, cursor)` |
| `invert(base)` | `Invert(base) (*Delta, error)` |
| `slice(start, end)`, `concat(other)` | `Slice(start, end)` (end < 0 for the end), `Concat(other)` |
| `length()`, `changeLength()` | `Length()`, `ChangeLength()` |
| `eachLine(fn, newline)` | `EachLine(fn, newline)`: return false from fn to stop |
| `AttributeMap.compose/diff/invert/transform` | `ComposeAttributes`, `DiffAttributes`, `InvertAttributes`, `TransformAttributes` |
| `Delta.registerEmbed(type, handler)` | `RegisterEmbed(type, handler)`, `UnregisterEmbed(type)` |

`Delta.Ops` is a plain slice of `Op` values: `Insert` (a string or an embed map), `Retain` (an `int` or an
embed change), `Delete` (an `int`) and `Attributes` (an `AttributeMap`, nil for none). `Attrs("bold",
true, "color", "red")` builds attributes; a nil value in a retain removes that attribute.

Where quill-delta throws, the Go methods return an `*Error` with the same message, such as
`cannot retain a string` for an embed change aimed at text. `DiffText` is the fast-diff 1.3.0 text diff
on its own.

## Embeds

Embeds are maps with one key, the embed type: `{"image": "cat.png"}`. To change an embed in place, as
Quill does for tables, register a handler for its type. Here the embed's data is itself a list of ops:

```go
type tableHandler struct{}

func (tableHandler) Compose(a, b any, keepNull bool) any {
	x, _ := quilldelta.FromValue(a)
	y, _ := quilldelta.FromValue(b)
	out, _ := x.Compose(y)
	return out.OpsValue()
}
// ... Invert and Transform the same way

quilldelta.RegisterEmbed("table", tableHandler{})
```

## Differences from quill-delta

- Results compare equal to quill-delta's as JSON values. Key order inside an op can differ: Go writes
  `{"insert":..,"attributes":..}` and keys inside maps in sorted order, where JavaScript keeps the order
  the keys were set in.
- A Go map has a single "no attributes" value (nil). quill-delta's attribute functions treat `null` and
  `undefined` arguments differently (and throw on some `null` paths); here both are nil. These calls are
  the only ones the compatibility tests leave out.
- An embed is expected to have one key, as in Quill. With several keys, the embed type is the first key
  in sorted order, where JavaScript takes the first one set.
- The convenience list methods (`filter`, `map`, `forEach`, `partition`, `reduce`) are left out: range
  over `delta.Ops` instead.

## Tests

```sh
cd testdata/js && npm install && cd ../..
QUILLDELTA_REQUIRE_JS=1 QUILLDELTA_SEEDS=1-100 go test ./...
```

Without Node the comparison tests are skipped and the rest still runs.

## License

MIT. The quill-delta parts are BSD-3-Clause (Slab, Inc.) and the fast-diff port is Apache-2.0 (Google);
see [NOTICE](NOTICE) and [LICENSE-APACHE](LICENSE-APACHE).
