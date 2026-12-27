package quilldelta

import (
	"fmt"
	"math"
	"strings"
)

// Op is one operation of a Delta. Exactly one of Insert, Retain and Delete is
// set:
//
//   - Insert: text (a string), or an embed such as map[string]any{"image": "cat.png"}
//   - Retain: a number of characters to keep (an int), or, to change an embed
//     in place, an embed change such as map[string]any{"table": ...}
//   - Delete: a number of characters to remove (more than 0)
//
// Attributes (bold, link, header, ...) go with inserts and retains. On a
// retain, an attribute set to nil removes it.
//
// Lengths count UTF-16 code units, as in JavaScript: "😀" has length 2.
type Op struct {
	Insert     any
	Retain     any
	Delete     int
	Attributes AttributeMap
}

// inf stands for JavaScript's Infinity in lengths.
const inf = math.MaxInt

// InsertText is an insert op for text.
func InsertText(text string, attributes AttributeMap) Op {
	return Op{Insert: text, Attributes: attributes}
}

// InsertEmbed is an insert op for an embed: a map with one key, the embed
// type, such as {"image": "cat.png"} or {"video": "https://..."}.
func InsertEmbed(embed map[string]any, attributes AttributeMap) Op {
	return Op{Insert: embed, Attributes: attributes}
}

// IsInsert reports whether the op inserts text or an embed.
func (op Op) IsInsert() bool { return op.kind() == "insert" }

// IsRetain reports whether the op keeps (and maybe formats) characters or
// changes an embed.
func (op Op) IsRetain() bool { return op.kind() == "retain" }

// IsDelete reports whether the op deletes characters.
func (op Op) IsDelete() bool { return op.kind() == "delete" }

// Text returns the inserted text and true for a text insert.
func (op Op) Text() (string, bool) {
	s, ok := op.Insert.(string)
	return s, ok && op.kind() == "insert"
}

// Embed returns the inserted embed and true for an embed insert.
func (op Op) Embed() (map[string]any, bool) {
	if op.kind() != "insert" {
		return nil, false
	}
	return asMap(op.Insert)
}

func (op Op) kind() string {
	if op.Delete > 0 {
		return "delete"
	}
	if op.retainCount() >= 0 || op.retainEmbed() != nil {
		return "retain"
	}
	return "insert"
}

// retainCount is the retain length, or -1 when Retain is not a number.
func (op Op) retainCount() int {
	if op.Retain == nil {
		return -1
	}
	if n, ok := op.Retain.(int); ok {
		return n
	}
	if f, ok := number(op.Retain); ok {
		if f >= float64(inf) {
			return inf
		}
		return int(f)
	}
	return -1
}

// retainEmbed is the embed change of a retain, or nil.
func (op Op) retainEmbed() map[string]any {
	m, _ := asMap(op.Retain)
	return m
}

// insertPresent is op.insert != null in JavaScript.
func (op Op) insertPresent() bool { return op.Insert != nil }

// insertTruthy is a truthy op.insert in JavaScript (an empty string is not).
func (op Op) insertTruthy() bool {
	switch x := op.Insert.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	}
	if f, ok := number(op.Insert); ok {
		return f != 0 && !math.IsNaN(f)
	}
	return true
}

// Length is the op's length: characters inserted, kept or deleted, and 1 for
// an embed.
func (op Op) Length() int {
	if op.Delete > 0 {
		return op.Delete
	}
	if n := op.retainCount(); n >= 0 {
		return n
	}
	if op.retainEmbed() != nil {
		return 1
	}
	if s, ok := op.Insert.(string); ok {
		return textLength(s)
	}
	return 1
}

// clone is a deep copy (lodash cloneDeep of the op object).
func (op Op) clone() Op {
	out := Op{Insert: clone(op.Insert), Retain: clone(op.Retain), Delete: op.Delete}
	if op.Attributes != nil {
		out.Attributes = op.Attributes.Clone()
	}
	return out
}

// equal is lodash isEqual of two op objects.
func (op Op) equal(other Op) bool {
	if op.Delete != other.Delete {
		return false
	}
	if (op.Insert == nil) != (other.Insert == nil) || (op.Insert != nil && !deepEqual(op.Insert, other.Insert)) {
		return false
	}
	if (op.Retain == nil) != (other.Retain == nil) || (op.Retain != nil && !deepEqual(op.Retain, other.Retain)) {
		return false
	}
	return attributesEqual(op.Attributes, other.Attributes)
}

// value is the op as a JSON-like map.
func (op Op) value() map[string]any {
	m := map[string]any{}
	switch {
	case op.Delete > 0:
		m["delete"] = op.Delete
	case op.Retain != nil:
		m["retain"] = op.Retain
	default:
		m["insert"] = op.Insert
	}
	if op.Attributes != nil {
		m["attributes"] = map[string]any(op.Attributes)
	}
	return m
}

// MarshalJSON writes the op as quill-delta does, such as
// {"insert":"Hi","attributes":{"bold":true}}.
func (op Op) MarshalJSON() ([]byte, error) {
	var b strings.Builder
	if err := op.writeJSON(&b); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

func (op Op) writeJSON(b *strings.Builder) error {
	b.WriteByte('{')
	var err error
	switch {
	case op.Delete > 0:
		b.WriteString(`"delete":`)
		b.WriteString(formatNumber(float64(op.Delete)))
	case op.Retain != nil:
		b.WriteString(`"retain":`)
		err = marshalValue(b, op.Retain, 1)
	default:
		b.WriteString(`"insert":`)
		err = marshalValue(b, op.Insert, 1)
	}
	if err != nil {
		return err
	}
	if op.Attributes != nil {
		b.WriteString(`,"attributes":`)
		if err := marshalValue(b, map[string]any(op.Attributes), 1); err != nil {
			return err
		}
	}
	b.WriteByte('}')
	return nil
}

// UnmarshalJSON reads one op.
func (op *Op) UnmarshalJSON(data []byte) error {
	v, err := parseJSON(data)
	if err != nil {
		return err
	}
	parsed, err := opFromValue(v)
	if err != nil {
		return err
	}
	*op = parsed
	return nil
}

// opFromValue reads an op from a JSON-like map.
func opFromValue(v any) (Op, error) {
	m, ok := asMap(normalize(v))
	if !ok {
		return Op{}, fmt.Errorf("quilldelta: an op must be an object, got %s", typeOf(v, true))
	}
	var op Op
	if d, ok := m["delete"]; ok {
		f, isNum := number(d)
		if !isNum {
			return Op{}, fmt.Errorf("quilldelta: delete must be a number")
		}
		op.Delete = int(f)
		if op.Delete <= 0 {
			// {"delete": 0} changes nothing; keep it as an empty retain.
			op.Delete = 0
			op.Retain = 0
		}
		return op, nil
	}
	if r, ok := m["retain"]; ok && r != nil {
		if f, isNum := number(r); isNum {
			op.Retain = int(f)
		} else {
			op.Retain = r
		}
	} else if ins, ok := m["insert"]; ok {
		op.Insert = ins
	}
	if a, ok := m["attributes"]; ok && a != nil {
		am, isMap := asMap(a)
		if !isMap {
			return Op{}, fmt.Errorf("quilldelta: attributes must be an object")
		}
		op.Attributes = AttributeMap(am)
	}
	return op, nil
}
