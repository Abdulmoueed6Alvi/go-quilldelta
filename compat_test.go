package quilldelta

// These tests run the same calls through quill-delta 5.1.0 in Node
// (testdata/js/compat.mjs) and through this package, and compare the results
// as JSON values. They are skipped when node or testdata/js/node_modules is
// missing, unless QUILLDELTA_REQUIRE_JS=1.
//
// QUILLDELTA_SEEDS picks the random seeds: comma-separated seeds or ranges such
// as "1-50" (default 1-3). QUILLDELTA_CALLS sets the rounds per seed (300).

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// deltaEmbed is the same embed handler as compat.mjs: an embed whose data is
// itself a list of ops, as Quill's table embed is.
type deltaEmbed struct{}

func mustOps(v any) *Delta {
	d, err := FromValue(v)
	if err != nil {
		panic(err)
	}
	return d
}

func (deltaEmbed) Compose(a, b any, keepNull bool) any {
	d, err := mustOps(a).Compose(mustOps(b))
	if err != nil {
		panic(err)
	}
	return d.OpsValue()
}

func (deltaEmbed) Invert(a, b any) any {
	d, err := mustOps(a).Invert(mustOps(b))
	if err != nil {
		panic(err)
	}
	return d.OpsValue()
}

func (deltaEmbed) Transform(a, b any, priority bool) any {
	d, err := mustOps(a).Transform(mustOps(b), priority)
	if err != nil {
		panic(err)
	}
	return d.OpsValue()
}

func init() { RegisterEmbed("delta", deltaEmbed{}) }

func nodeDir(t testing.TB) string {
	dir := filepath.Join("testdata", "js")
	if _, err := exec.LookPath("node"); err == nil {
		if _, err := os.Stat(filepath.Join(dir, "node_modules", "quill-delta")); err == nil {
			return dir
		}
	}
	if os.Getenv("QUILLDELTA_REQUIRE_JS") == "1" {
		t.Fatal("node and testdata/js/node_modules are needed: cd testdata/js && npm install")
	}
	t.Skip("needs node and `npm install` in testdata/js")
	return ""
}

func runJS(t testing.TB, dir string, lines []string) []string {
	cmd := exec.Command("node", "compat.mjs")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("compat.mjs failed: %v\n%s", err, errOut.String())
	}
	var results []string
	sc := bufio.NewScanner(&out)
	sc.Buffer(make([]byte, 1<<20), 1<<28)
	for sc.Scan() {
		results = append(results, sc.Text())
	}
	return results
}

// canonical re-writes JSON with sorted keys, so results compare as values.
func canonical(s string) string {
	v, err := parseJSON([]byte(s))
	if err != nil {
		return "<invalid JSON: " + s + ">"
	}
	var b strings.Builder
	if err := marshalValue(&b, v, 0); err != nil {
		return "<" + err.Error() + ">"
	}
	return b.String()
}

type skipCall struct{}

func asDelta(v any) *Delta {
	if v == nil {
		return &Delta{}
	}
	return mustOps(v)
}

func intOf(v any) int {
	f, _ := number(v)
	if math.IsInf(f, 1) || f >= float64(inf) {
		return inf
	}
	return int(f)
}

func attrsOf(v any) AttributeMap {
	m, ok := asMap(v)
	if !ok {
		return nil
	}
	return AttributeMap(m)
}

func cursorOf(v any) *Cursor {
	if v == nil {
		return nil
	}
	if _, ok := number(v); ok {
		return CursorAt(intOf(v))
	}
	m, _ := asMap(v)
	rangeOf := func(key string) *Range {
		r, ok := asMap(m[key])
		if !ok {
			return nil
		}
		return &Range{Index: intOf(r["index"]), Length: intOf(r["length"])}
	}
	c := &Cursor{}
	if r := rangeOf("oldRange"); r != nil {
		c.OldRange = *r
	}
	c.NewRange = rangeOf("newRange")
	return c
}

// runGo runs one call through this package, as compat.mjs runs it through
// quill-delta.
func runGo(call map[string]any) (any, error) {
	a, b := call["a"], call["b"]
	priority, _ := call["priority"].(bool)
	switch call["op"] {
	case "build":
		d := &Delta{}
		for _, c := range call["calls"].([]any) {
			args := c.([]any)
			var attrs AttributeMap
			if len(args) > 2 {
				attrs = attrsOf(args[2])
			}
			switch args[0] {
			case "insert":
				if s, ok := args[1].(string); ok {
					d.Insert(s, attrs)
				} else {
					m, _ := asMap(args[1])
					d.InsertEmbed(m, attrs)
				}
			case "retain":
				if m, ok := asMap(args[1]); ok {
					d.RetainEmbed(m, attrs)
				} else {
					d.Retain(intOf(args[1]), attrs)
				}
			case "delete":
				d.Delete(intOf(args[1]))
			}
		}
		return d, nil
	case "compose":
		return asDelta(a).Compose(asDelta(b))
	case "transform":
		return asDelta(a).Transform(asDelta(b), priority)
	case "transformPosition":
		return asDelta(a).TransformPosition(intOf(call["index"]), priority), nil
	case "diff":
		return asDelta(a).DiffWithCursor(asDelta(b), cursorOf(call["cursor"]))
	case "invert":
		return asDelta(a).Invert(asDelta(b))
	case "slice":
		end := -1
		if e, ok := call["end"]; ok {
			end = intOf(e)
		}
		return asDelta(a).Slice(intOf(call["start"]), end), nil
	case "concat":
		return asDelta(a).Concat(asDelta(b)), nil
	case "length":
		d := asDelta(a)
		return map[string]any{"length": d.Length(), "changeLength": d.ChangeLength()}, nil
	case "chop":
		return asDelta(a).Chop(), nil
	case "eachLine":
		var lines []any
		stop, hasStop := call["stop"]
		newline, _ := call["newline"].(string)
		asDelta(a).EachLine(func(line *Delta, attributes AttributeMap, i int) bool {
			lines = append(lines, []any{line.value(), map[string]any(attributes), i})
			return !(hasStop && stop != nil && i >= intOf(stop))
		}, newline)
		if lines == nil {
			lines = []any{}
		}
		return lines, nil
	case "attr":
		args := call["args"].([]any)
		maps := make([]AttributeMap, 2)
		for i := 0; i < 2; i++ {
			switch x := args[i].(type) {
			case string:
				if x != "__undefined__" {
					return nil, errSkip
				}
			case nil:
				// JavaScript's null behaves unlike undefined here (it throws
				// on some paths); a Go map has only one "no attributes".
				return nil, errSkip
			default:
				maps[i] = attrsOf(x)
			}
		}
		flag := len(args) > 2 && args[2] == true
		var r AttributeMap
		switch call["fn"] {
		case "compose":
			r = ComposeAttributes(maps[0], maps[1], flag)
		case "diff":
			r = DiffAttributes(maps[0], maps[1])
		case "invert":
			r = InvertAttributes(maps[0], maps[1])
		case "transform":
			r = TransformAttributes(maps[0], maps[1], flag)
		}
		if r == nil {
			return map[string]any{"r": "undefined"}, nil
		}
		return map[string]any{"r": map[string]any(r)}, nil
	case "fastDiff":
		cleanup, _ := call["cleanup"].(bool)
		diffs, err := DiffText(a.(string), b.(string), cursorOf(call["cursor"]), cleanup)
		if err != nil {
			return nil, err
		}
		out := make([]any, len(diffs))
		for i, d := range diffs {
			out[i] = []any{d.Op, d.Text}
		}
		return out, nil
	case "roundtrip":
		doc, change := asDelta(a), asDelta(b)
		after, err := doc.Compose(change)
		if err != nil {
			return nil, err
		}
		inverted, err := change.Invert(doc)
		if err != nil {
			return nil, err
		}
		back, err := after.Compose(inverted)
		if err != nil {
			return nil, err
		}
		diff, err := doc.Diff(after)
		if err != nil {
			return nil, err
		}
		return map[string]any{"after": after.value(), "inverted": inverted.value(), "back": back.value(), "diff": diff.value()}, nil
	}
	return nil, fmt.Errorf("unknown op %v", call["op"])
}

var errSkip = errors.New("skip")

// goLine runs one JSON call and writes the result the way compat.mjs does.
func goLine(line string) (out string, skip bool) {
	defer func() {
		if r := recover(); r != nil {
			var e *Error
			if err, ok := r.(error); ok && errors.As(err, &e) {
				out = `{"error":"Error","message":` + quote(e.msg) + `}`
				return
			}
			panic(r)
		}
	}()
	v, err := parseJSON([]byte(line))
	if err != nil {
		return "<bad call>", false
	}
	call, _ := asMap(v)
	result, err := runGo(call)
	if err == errSkip {
		return "", true
	}
	if err != nil {
		var e *Error
		switch {
		case errors.As(err, &e):
			return `{"error":"Error","message":` + quote(e.msg) + `}`, false
		case err == ErrDiffTooDeep:
			return `{"error":"RangeError","message":"Maximum call stack size exceeded"}`, false
		case err == errCleanup:
			return `{"error":"TypeError"}`, false
		}
		return `{"error":"Go","message":` + quote(err.Error()) + `}`, false
	}
	var b strings.Builder
	b.WriteString(`{"ok":`)
	if err := marshalValue(&b, result, 0); err != nil {
		return "<" + err.Error() + ">", false
	}
	b.WriteString("}")
	return b.String(), false
}

func quote(s string) string {
	var b strings.Builder
	writeString(&b, s)
	return b.String()
}

func same(goOut, jsOut string) bool {
	if canonical(goOut) == canonical(jsOut) {
		return true
	}
	// TypeError messages are V8's own wording; only the kind has to match.
	return strings.HasPrefix(goOut, `{"error":"TypeError"`) && strings.HasPrefix(jsOut, `{"error":"TypeError"`)
}

// check runs the lines in both and returns the first difference, and how many
// calls were compared and skipped.
func check(t testing.TB, lines []string) (string, int, int) {
	dir := nodeDir(t)
	jsOut := runJS(t, dir, lines)
	if len(jsOut) != len(lines) {
		t.Fatalf("compat.mjs returned %d lines for %d calls", len(jsOut), len(lines))
	}
	compared, skipped := 0, 0
	for i, line := range lines {
		goOut, skip := goLine(line)
		if skip {
			skipped++
			continue
		}
		compared++
		if !same(goOut, jsOut[i]) {
			return fmt.Sprintf("call %s\n  go: %s\n  js: %s", line, goOut, jsOut[i]), compared, skipped
		}
	}
	return "", compared, skipped
}

func TestHandpickedCallsMatchQuillDelta(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "handpicked.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(string(data), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	msg, compared, skipped := check(t, lines)
	if msg != "" {
		t.Fatal(msg)
	}
	t.Logf("%d hand-picked calls match quill-delta 5.1.0 (%d skipped)", compared, skipped)
}

func seeds() []int {
	spec := os.Getenv("QUILLDELTA_SEEDS")
	if spec == "" {
		spec = "1-3"
	}
	var out []int
	for _, part := range strings.Split(spec, ",") {
		first, last, found := strings.Cut(strings.TrimSpace(part), "-")
		lo, _ := strconv.Atoi(first)
		hi := lo
		if found {
			hi, _ = strconv.Atoi(last)
		}
		for s := lo; s <= hi; s++ {
			out = append(out, s)
		}
	}
	return out
}

func TestRandomCallsMatchQuillDelta(t *testing.T) {
	rounds := 300
	if n, err := strconv.Atoi(os.Getenv("QUILLDELTA_CALLS")); err == nil && n > 0 {
		rounds = n
	}
	total, totalSkipped := 0, 0
	for _, seed := range seeds() {
		msg, compared, skipped := check(t, newGen(seed).calls(rounds))
		total += compared
		totalSkipped += skipped
		if msg != "" {
			t.Fatalf("seed %d: %s", seed, msg)
		}
	}
	t.Logf("%d random calls match quill-delta 5.1.0 (%d skipped)", total, totalSkipped)
}

// ---------------------------------------------------------------- generator

// gen makes random documents and changes. The same seed gives the same calls
// on every run (a small linear congruential generator, no global state).
type gen struct{ state int64 }

var genWords = []string{"a", "b", "ab", "the", "cat", " ", "  ", "\n", "\n\n", "é", "😀", "x😀y", "中文",
	"hello world", "\t", ".", "Ab"}
var genAttrKeys = []string{"bold", "italic", "color", "link", "header", "align", "list"}

func newGen(seed int) *gen { return &gen{state: (int64(seed)*2654435761 + 1) & 0x7FFFFFFF} }

func (g *gen) rand() float64 {
	g.state = (g.state*1103515245 + 12345) & 0x7FFFFFFF
	return float64(g.state) / 2147483648.0
}

func (g *gen) randInt(lo, hi int) int { return lo + int(math.Floor(g.rand()*float64(hi-lo+1))) }

func choice[T any](g *gen, list []T) T { return list[int(math.Floor(g.rand()*float64(len(list))))] }

func (g *gen) text(maxWords int) string {
	var b strings.Builder
	n := g.randInt(1, maxWords)
	for i := 0; i < n; i++ {
		b.WriteString(choice(g, genWords))
	}
	return b.String()
}

func (g *gen) value(allowNull bool) any {
	x := g.rand()
	switch {
	case allowNull && x < 0.2:
		return nil
	case x < 0.45:
		return true
	case x < 0.65:
		return choice(g, []string{"red", "blue", "https://a.example", ""})
	case x < 0.8:
		return float64(choice(g, []int{1, 2, 3, 0}))
	case x < 0.9:
		return false
	}
	return map[string]any{"v": float64(choice(g, []int{1, 2}))}
}

func (g *gen) attrs(allowNull bool, prob float64) AttributeMap {
	if g.rand() > prob {
		return nil
	}
	keys := append([]string(nil), genAttrKeys...)
	n := g.randInt(1, 3)
	out := AttributeMap{}
	for i := 0; i < n; i++ {
		k := int(math.Floor(g.rand() * float64(len(keys))))
		key := keys[k]
		keys = append(keys[:k:k], keys[k+1:]...)
		out[key] = g.value(allowNull)
	}
	return out
}

func (g *gen) embed(depth int) map[string]any {
	if depth < 1 && g.rand() < 0.4 {
		return map[string]any{"delta": g.document(depth+1, 3).OpsValue()}
	}
	return map[string]any{"image": choice(g, []string{"a.png", "b.png"})}
}

func (g *gen) document(depth, maxOps int) *Delta {
	d := &Delta{}
	n := g.randInt(0, maxOps)
	for i := 0; i < n; i++ {
		if g.rand() < 0.12 {
			d.InsertEmbed(g.embed(depth), g.attrs(false, 0.4))
		} else {
			d.Insert(g.text(6), g.attrs(false, 0.4))
		}
	}
	if g.rand() < 0.8 {
		d.Insert("\n", g.attrs(false, 0.4))
	}
	return d
}

func (g *gen) insertOp() Op {
	var op Op
	if g.rand() < 0.1 {
		op.Insert = g.embed(0)
	} else {
		op.Insert = g.text(3)
	}
	op.Attributes = g.attrs(false, 0.4)
	return op
}

func (g *gen) change(doc *Delta, depth int) *Delta {
	var ops []Op
	for _, op := range doc.Ops {
		length := op.Length()
		pos := 0
		for pos < length {
			n := g.randInt(1, max(1, length-pos))
			kind := g.rand()
			if kind < 0.18 {
				ops = append(ops, g.insertOp())
				continue
			}
			embed, isEmbed := op.Embed()
			_, hasDelta := embed["delta"]
			switch {
			case kind < 0.45:
				ops = append(ops, Op{Delete: n})
			case kind < 0.65 && isEmbed && hasDelta && depth < 1:
				inner := mustOps(embed["delta"])
				ops = append(ops, Op{Retain: map[string]any{"delta": g.change(inner, depth+1).OpsValue()}, Attributes: g.attrs(true, 0.4)})
				n = 1
			case kind >= 0.65 && kind < 0.655:
				// sometimes wrong on purpose: an embed retain on text
				ops = append(ops, Op{Retain: map[string]any{"delta": []any{map[string]any{"insert": "z"}}}})
				n = 1
			default:
				ops = append(ops, Op{Retain: n, Attributes: g.attrs(true, 0.4)})
			}
			pos += n
		}
	}
	if g.rand() < 0.3 {
		ops = append(ops, g.insertOp())
	}
	if g.rand() < 0.1 {
		ops = append(ops, Op{Retain: g.randInt(1, 5)})
	}
	d := &Delta{}
	for _, op := range ops {
		d.Push(op)
	}
	return d
}

func (g *gen) apply(doc, change *Delta) (result *Delta) {
	defer func() {
		if r := recover(); r != nil {
			result = doc // the embed handler threw
		}
	}()
	out, err := doc.Compose(change)
	if err != nil {
		return doc
	}
	return out
}

func (g *gen) cursor(text string) any {
	x := g.rand()
	n := textLength(text)
	if x < 0.5 {
		return nil
	}
	if x < 0.75 {
		return float64(g.randInt(-1, n+1))
	}
	oldLength := choice(g, []int{0, 0, 1, 2})
	return map[string]any{
		"oldRange": map[string]any{"index": float64(g.randInt(0, n)), "length": float64(oldLength)},
		"newRange": map[string]any{"index": float64(g.randInt(0, n+2)), "length": float64(choice(g, []int{0, 0, 1}))},
	}
}

func plain(doc *Delta) string {
	var b strings.Builder
	for _, op := range doc.Ops {
		if s, ok := op.Text(); ok {
			b.WriteString(s)
		} else {
			b.WriteString("\x00")
		}
	}
	return b.String()
}

func (g *gen) withCursor(call map[string]any, text string) map[string]any {
	if c := g.cursor(text); c != nil {
		call["cursor"] = c
	}
	return call
}

func (g *gen) attrArg() any {
	x := g.rand()
	switch {
	case x < 0.08:
		return nil
	case x < 0.15:
		return "__undefined__"
	case x < 0.2:
		return "str"
	}
	a := g.attrs(true, 1.0)
	if a == nil {
		return map[string]any{}
	}
	return map[string]any(a)
}

func runeSub(s string, from, to int) string {
	r := []rune(s)
	from, to = min(from, len(r)), min(to, len(r))
	return string(r[from:to])
}

// calls makes count rounds of random calls, as JSON lines.
func (g *gen) calls(count int) []string {
	var out []map[string]any
	for round := 0; round < count; round++ {
		// Now and then a longer document, so the text diff takes its slower paths.
		var doc *Delta
		if g.rand() < 0.15 {
			doc = g.document(0, 30)
		} else {
			doc = g.document(0, 6)
		}
		x := g.rand()
		switch {
		case x < 0.2:
			out = append(out, map[string]any{"op": "compose", "a": doc.OpsValue(), "b": g.change(doc, 0).OpsValue()})
			c1 := g.change(doc, 0)
			out = append(out, map[string]any{"op": "compose", "a": c1.OpsValue(), "b": g.change(g.apply(doc, c1), 0).OpsValue()})
		case x < 0.38:
			a, b := g.change(doc, 0), g.change(doc, 0)
			out = append(out, map[string]any{"op": "transform", "a": a.OpsValue(), "b": b.OpsValue(), "priority": g.rand() < 0.5})
			out = append(out, map[string]any{"op": "transformPosition", "a": a.OpsValue(), "index": float64(g.randInt(0, doc.Length()+2)),
				"priority": g.rand() < 0.5})
		case x < 0.56:
			var other *Delta
			if g.rand() < 0.3 {
				other = g.document(0, 6)
			} else {
				other = g.apply(doc, g.change(doc, 0))
			}
			for _, op := range other.Ops {
				if !op.IsInsert() {
					other = g.document(0, 6)
					break
				}
			}
			out = append(out, g.withCursor(map[string]any{"op": "diff", "a": doc.OpsValue(), "b": other.OpsValue()}, plain(doc)))
		case x < 0.7:
			out = append(out, map[string]any{"op": "roundtrip", "a": doc.OpsValue(), "b": g.change(doc, 0).OpsValue()})
			out = append(out, map[string]any{"op": "invert", "a": g.change(doc, 0).OpsValue(), "b": doc.OpsValue()})
		case x < 0.76:
			n := doc.Length()
			call := map[string]any{"op": "slice", "a": doc.OpsValue(), "start": float64(g.randInt(0, n+1))}
			if g.rand() < 0.7 {
				call["end"] = float64(g.randInt(0, n+2))
			}
			out = append(out, call)
			out = append(out, map[string]any{"op": "concat", "a": g.change(doc, 0).OpsValue(), "b": g.change(doc, 0).OpsValue()})
		case x < 0.82:
			call := map[string]any{"op": "eachLine", "a": doc.OpsValue()}
			if g.rand() < 0.3 {
				call["stop"] = float64(g.randInt(0, 3))
			}
			if g.rand() < 0.2 {
				call["newline"] = choice(g, []string{"a", " ", "\n\n", "😀"})
			}
			out = append(out, call)
			out = append(out, map[string]any{"op": "length", "a": g.change(doc, 0).OpsValue()})
			out = append(out, map[string]any{"op": "chop", "a": g.change(doc, 0).OpsValue()})
		case x < 0.88:
			var calls []any
			n := g.randInt(1, 8)
			for i := 0; i < n; i++ {
				m := g.rand()
				switch {
				case m < 0.4:
					a := g.attrs(true, 0.4)
					if a == nil {
						calls = append(calls, []any{"insert", g.text(2)})
					} else {
						calls = append(calls, []any{"insert", g.text(2), map[string]any(a)})
					}
				case m < 0.5:
					calls = append(calls, []any{"insert", g.embed(0)})
				case m < 0.75:
					a := g.attrs(true, 0.4)
					length := float64(g.randInt(-1, 4))
					if a == nil {
						calls = append(calls, []any{"retain", length})
					} else {
						calls = append(calls, []any{"retain", length, map[string]any(a)})
					}
				case m < 0.8:
					calls = append(calls, []any{"retain", map[string]any{"delta": []any{map[string]any{"insert": "q"}}}})
				default:
					calls = append(calls, []any{"delete", float64(g.randInt(-1, 4))})
				}
			}
			out = append(out, map[string]any{"op": "build", "calls": calls})
		case x < 0.94:
			fn := choice(g, []string{"compose", "diff", "invert", "transform"})
			args := []any{g.attrArg(), g.attrArg()}
			if fn == "invert" {
				for i, v := range args {
					if v == "str" {
						args[i] = map[string]any{}
					}
				}
			}
			if fn == "compose" || fn == "transform" {
				args = append(args, g.rand() < 0.5)
			}
			out = append(out, map[string]any{"op": "attr", "fn": fn, "args": args})
		default:
			size := 8
			if g.rand() < 0.3 {
				size = 40
			}
			ta, tb := g.text(size), g.text(size)
			if g.rand() < 0.5 {
				edits := g.randInt(1, 4)
				for e := 0; e < edits; e++ {
					length := len([]rune(tb))
					i, j := g.randInt(0, length), g.randInt(0, length)
					if i > j {
						i, j = j, i
					}
					tb = runeSub(tb, 0, i) + g.text(2) + runeSub(tb, j, len([]rune(tb)))
				}
				if g.rand() < 0.3 {
					third := len([]rune(ta)) / 3
					tb = runeSub(ta, 0, third) + tb + runeSub(ta, third, len([]rune(ta)))
				}
			}
			out = append(out, g.withCursor(map[string]any{"op": "fastDiff", "a": ta, "b": tb, "cleanup": g.rand() < 0.6}, ta))
		}
	}
	lines := make([]string, len(out))
	for i, call := range out {
		var b strings.Builder
		if err := marshalValue(&b, call, 0); err != nil {
			panic(err)
		}
		lines[i] = b.String()
	}
	return lines
}
