package quilldelta

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
)

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBuildingMergesOps(t *testing.T) {
	d := new(Delta).Insert("a", nil).Insert("b", nil).Insert("c", Attrs("bold", true)).Retain(0, nil).Delete(0)
	if got := mustJSON(t, d); got != `{"ops":[{"insert":"ab"},{"insert":"c","attributes":{"bold":true}}]}` {
		t.Fatal(got)
	}
	// An insert goes before a delete at the same place.
	d = new(Delta).Retain(1, nil).Delete(2).Insert("x", nil)
	if got := mustJSON(t, d); got != `{"ops":[{"retain":1},{"insert":"x"},{"delete":2}]}` {
		t.Fatal(got)
	}
	d = new(Delta).Delete(1).Insert("x", nil)
	if got := mustJSON(t, d); got != `{"ops":[{"insert":"x"},{"delete":1}]}` {
		t.Fatal(got)
	}
	// Empty attributes are left off; nil values stay (they remove formatting).
	d = new(Delta).Insert("a", AttributeMap{}).Retain(2, Attrs("bold", nil))
	if got := mustJSON(t, d); got != `{"ops":[{"insert":"a"},{"retain":2,"attributes":{"bold":null}}]}` {
		t.Fatal(got)
	}
}

func TestPushCopiesTheOp(t *testing.T) {
	attrs := Attrs("color", "red")
	embed := map[string]any{"image": "a.png"}
	d := new(Delta).InsertEmbed(embed, attrs)
	attrs["color"] = "blue"
	embed["image"] = "b.png"
	if got := d.String(); got != `{"ops":[{"insert":{"image":"a.png"},"attributes":{"color":"red"}}]}` {
		t.Fatal(got)
	}
}

func TestGoValuesAreAccepted(t *testing.T) {
	type link struct {
		Href string `json:"href"`
	}
	d := new(Delta).
		InsertEmbed(map[string]any{"image": map[string]string{"src": "a.png"}}, nil).
		Insert("x", Attrs("link", link{Href: "https://a.example"}, "size", 3))
	if got := d.String(); got != `{"ops":[{"insert":{"image":{"src":"a.png"}}},{"insert":"x","attributes":{"link":{"href":"https://a.example"},"size":3}}]}` {
		t.Fatal(got)
	}
	// int 3 and float64 3 are the same value.
	other := new(Delta).InsertEmbed(map[string]any{"image": map[string]any{"src": "a.png"}}, nil).
		Insert("x", Attrs("link", map[string]any{"href": "https://a.example"}, "size", 3.0))
	if !d.Equal(other) {
		t.Fatal("not equal")
	}
}

func TestJSONRoundTrip(t *testing.T) {
	in := `{"ops":[{"insert":"\ud83d"},{"insert":"x","attributes":{"bold":true,"color":null}},{"insert":{"video":"v.mp4"}},{"retain":3,"attributes":{}},{"delete":2}]}`
	d, err := FromJSON([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if got := d.String(); got != in {
		t.Fatalf("got  %s\nwant %s", got, in)
	}
	bare, err := FromJSON([]byte(`[{"insert":"a"}]`))
	if err != nil || bare.String() != `{"ops":[{"insert":"a"}]}` {
		t.Fatal(bare, err)
	}
	if _, err := FromJSON([]byte(`{"ops":[{"delete":"x"}]}`)); err == nil {
		t.Fatal("want an error")
	}
	if _, err := FromJSON([]byte(`{"ops":`)); err == nil {
		t.Fatal("want an error")
	}
}

func TestSurrogatePairs(t *testing.T) {
	d := new(Delta).Insert("a😀b", nil)
	if d.Length() != 4 {
		t.Fatal(d.Length())
	}
	// Cutting through an emoji keeps each half, as JavaScript does ...
	left, right := d.Slice(0, 2), d.Slice(2, -1)
	if left.String() != `{"ops":[{"insert":"a\ud83d"}]}` || right.String() != `{"ops":[{"insert":"\ude00b"}]}` {
		t.Fatal(left, right)
	}
	// ... and putting them back together gives the emoji again.
	joined := left.Concat(right)
	if s, _ := joined.Ops[0].Text(); s != "a😀b" || len(joined.Ops) != 1 {
		t.Fatalf("%q", s)
	}
}

func TestOpHelpers(t *testing.T) {
	ins := InsertText("hé😀", Attrs("bold", true))
	if !ins.IsInsert() || ins.Length() != 4 {
		t.Fatal(ins)
	}
	emb := InsertEmbed(map[string]any{"image": "a.png"}, nil)
	if m, ok := emb.Embed(); !ok || m["image"] != "a.png" || emb.Length() != 1 {
		t.Fatal(emb)
	}
	if !(Op{Retain: 3}).IsRetain() || !(Op{Delete: 2}).IsDelete() || (Op{Retain: map[string]any{"t": 1}}).Length() != 1 {
		t.Fatal("kinds")
	}
}

func TestErrors(t *testing.T) {
	doc := new(Delta).Insert("abc", nil)
	_, err := doc.Compose(new(Delta).RetainEmbed(map[string]any{"table": []any{}}, nil))
	var e *Error
	if !errors.As(err, &e) || err.Error() != "cannot retain a string" {
		t.Fatal(err)
	}
	_, err = new(Delta).InsertEmbed(map[string]any{"table": 1}, nil).Compose(new(Delta).RetainEmbed(map[string]any{"table": 2}, nil))
	if err == nil || err.Error() != `no handlers for embed type "table"` {
		t.Fatal(err)
	}
	_, err = doc.Diff(new(Delta).Retain(1, nil))
	if err == nil || err.Error() != "diff() called on non-document" {
		t.Fatal(err)
	}
}

type counter struct{}

func (counter) Compose(a, b any, keepNull bool) any {
	x, _ := number(a)
	y, _ := number(b)
	return x + y
}
func (counter) Invert(a, b any) any {
	x, _ := number(a)
	return -x
}
func (counter) Transform(a, b any, priority bool) any { return b }

func TestEmbedHandlers(t *testing.T) {
	RegisterEmbed("counter", counter{})
	defer UnregisterEmbed("counter")
	doc := new(Delta).InsertEmbed(map[string]any{"counter": 1}, nil)
	change := new(Delta).RetainEmbed(map[string]any{"counter": 2}, nil)
	out, err := doc.Compose(change)
	if err != nil || out.String() != `{"ops":[{"insert":{"counter":3}}]}` {
		t.Fatal(out, err)
	}
	undo, err := change.Invert(doc)
	if err != nil || undo.String() != `{"ops":[{"retain":{"counter":-2}}]}` {
		t.Fatal(undo, err)
	}
}

func TestEachLineStops(t *testing.T) {
	doc := new(Delta).Insert("a\nb\nc\n", nil)
	var seen []int
	doc.EachLine(func(line *Delta, attributes AttributeMap, i int) bool {
		seen = append(seen, i)
		return i < 1
	}, "")
	if len(seen) != 2 {
		t.Fatal(seen)
	}
}

func TestConcurrentUse(t *testing.T) {
	doc := new(Delta).Insert("Hello world\n", nil)
	change := new(Delta).Retain(6, nil).Insert("brave ", Attrs("italic", true))
	want, _ := doc.Compose(change)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				got, err := doc.Compose(change)
				if err != nil || !got.Equal(want) {
					t.Error("different result")
					return
				}
				if _, err := doc.Diff(got); err != nil {
					t.Error(err)
					return
				}
				RegisterEmbed("x", counter{})
			}
		}()
	}
	wg.Wait()
	UnregisterEmbed("x")
}

func TestDiffTextExported(t *testing.T) {
	diffs, err := DiffText("The cat sat.", "The bat sat on it.", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []TextDiff{{DiffEqual, "The "}, {DiffDelete, "c"}, {DiffInsert, "b"}, {DiffEqual, "at sat"}, {DiffInsert, " on it"}, {DiffEqual, "."}}
	if len(diffs) != len(want) {
		t.Fatal(diffs)
	}
	for i := range want {
		if diffs[i] != want[i] {
			t.Fatal(diffs)
		}
	}
	// The cursor says which x was deleted: "xxx" -> "xx".
	at1, _ := DiffText("xxx", "xx", CursorAt(1), false)
	if len(at1) != 2 || at1[0] != (TextDiff{DiffDelete, "x"}) || at1[1] != (TextDiff{DiffEqual, "xx"}) {
		t.Fatal(at1)
	}
	at3, _ := DiffText("xxx", "xx", CursorAt(3), false)
	if len(at3) != 2 || at3[0] != (TextDiff{DiffEqual, "xx"}) || at3[1] != (TextDiff{DiffDelete, "x"}) {
		t.Fatal(at3)
	}
}
