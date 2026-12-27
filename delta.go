package quilldelta

import (
	"fmt"
	"strings"
)

// Delta is a rich text document, or a change to one, as a list of ops. It
// works like quill-delta's Delta: build one with Insert, Retain and Delete,
// then Compose, Transform, Diff or Invert it. Every result is the same as
// quill-delta 5.1.0's, and lengths count UTF-16 code units, as JavaScript's
// do.
//
// The zero value is an empty delta, ready to use.
type Delta struct {
	Ops []Op
}

// New returns a delta with the given ops, kept as they are (like
// new Delta(ops) in JavaScript). Use Push to add ops with merging.
func New(ops ...Op) *Delta {
	return &Delta{Ops: append([]Op(nil), ops...)}
}

// FromJSON reads a delta from JSON: {"ops": [...]} or a bare list of ops.
// Lone UTF-16 surrogates ("\ud83d") are kept, as JavaScript keeps them.
func FromJSON(data []byte) (*Delta, error) {
	v, err := parseJSON(data)
	if err != nil {
		return nil, err
	}
	return FromValue(v)
}

// FromValue reads a delta from JSON-like Go values: a list of op maps, or a
// map with an "ops" list (as encoding/json or ParseJSON give them).
func FromValue(v any) (*Delta, error) {
	switch x := v.(type) {
	case *Delta:
		return New(x.Ops...), nil
	case Delta:
		return New(x.Ops...), nil
	case []Op:
		return New(x...), nil
	}
	v = normalize(v)
	if m, ok := asMap(v); ok {
		ops, has := m["ops"]
		if !has {
			return nil, fmt.Errorf("quilldelta: a delta needs an \"ops\" list")
		}
		v = ops
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("quilldelta: a delta must be a list of ops, got %s", typeOf(v, true))
	}
	d := &Delta{Ops: make([]Op, 0, len(list))}
	for i, item := range list {
		op, err := opFromValue(item)
		if err != nil {
			return nil, fmt.Errorf("quilldelta: op %d: %w", i, err)
		}
		d.Ops = append(d.Ops, op)
	}
	return d, nil
}

// value is the delta as JSON-like values: {"ops": [...]}.
func (d *Delta) value() map[string]any {
	return map[string]any{"ops": d.opsValue()}
}

// opsValue is the ops as a list of JSON-like maps, for embed handlers whose
// data is itself a list of ops.
func (d *Delta) opsValue() []any {
	out := make([]any, len(d.Ops))
	for i, op := range d.Ops {
		out[i] = op.value()
	}
	return out
}

// OpsValue returns the ops as plain JSON-like values ([]any of
// map[string]any), the form an EmbedHandler gets and returns when the embed's
// data is itself a list of ops (like Quill's table embed).
func (d *Delta) OpsValue() []any { return d.opsValue() }

// MarshalJSON writes {"ops":[...]}.
func (d *Delta) MarshalJSON() ([]byte, error) {
	var b strings.Builder
	b.WriteString(`{"ops":[`)
	for i, op := range d.Ops {
		if i > 0 {
			b.WriteByte(',')
		}
		if err := op.writeJSON(&b); err != nil {
			return nil, err
		}
	}
	b.WriteString("]}")
	return []byte(b.String()), nil
}

// UnmarshalJSON reads {"ops": [...]} or a bare list of ops.
func (d *Delta) UnmarshalJSON(data []byte) error {
	parsed, err := FromJSON(data)
	if err != nil {
		return err
	}
	d.Ops = parsed.Ops
	return nil
}

// String returns the delta's JSON.
func (d *Delta) String() string {
	data, err := d.MarshalJSON()
	if err != nil {
		return fmt.Sprintf("<quilldelta: %v>", err)
	}
	return string(data)
}

// Clone returns a deep copy.
func (d *Delta) Clone() *Delta {
	out := &Delta{Ops: make([]Op, len(d.Ops))}
	for i, op := range d.Ops {
		out.Ops[i] = op.clone()
	}
	return out
}

// Equal reports whether both deltas have the same ops.
func (d *Delta) Equal(other *Delta) bool {
	if len(d.Ops) != len(other.Ops) {
		return false
	}
	for i := range d.Ops {
		if !d.Ops[i].equal(other.Ops[i]) {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------- building

// Insert inserts text, with optional attributes (nil for none).
func (d *Delta) Insert(text string, attributes AttributeMap) *Delta {
	if text == "" {
		return d
	}
	return d.push(withAttributes(Op{Insert: text}, attributes), true)
}

// InsertEmbed inserts an embed, a map with one key for the embed type, such as
// {"image": "cat.png"}.
func (d *Delta) InsertEmbed(embed map[string]any, attributes AttributeMap) *Delta {
	return d.push(withAttributes(Op{Insert: normalize(embed)}, attributes), true)
}

// Retain keeps length characters, optionally changing their attributes (a nil
// value removes an attribute). A length of 0 or less adds nothing.
func (d *Delta) Retain(length int, attributes AttributeMap) *Delta {
	if length <= 0 {
		return d
	}
	return d.push(withAttributes(Op{Retain: length}, attributes), true)
}

// RetainEmbed changes an embed in place, such as {"table": change}; the embed
// type needs a handler (see RegisterEmbed).
func (d *Delta) RetainEmbed(change map[string]any, attributes AttributeMap) *Delta {
	return d.push(withAttributes(Op{Retain: normalize(change)}, attributes), true)
}

// Delete deletes length characters. A length of 0 or less adds nothing.
func (d *Delta) Delete(length int) *Delta {
	if length <= 0 {
		return d
	}
	return d.push(Op{Delete: length}, true)
}

func withAttributes(op Op, attributes AttributeMap) Op {
	if len(attributes) > 0 {
		op.Attributes = attributes
	}
	return op
}

// Push adds an op at the end, merging it with the last op where it can (two
// inserts with the same attributes become one, as do retains and deletes),
// and putting an insert before a delete at the same place.
func (d *Delta) Push(op Op) *Delta { return d.push(op, true) }

func (d *Delta) push(newOp Op, copyOp bool) *Delta {
	if copyOp {
		newOp.Insert = normalize(newOp.Insert)
		newOp.Retain = normalize(newOp.Retain)
		newOp = newOp.clone()
	}
	index := len(d.Ops)
	if index > 0 {
		lastOp := d.Ops[index-1]
		if newOp.Delete > 0 && lastOp.Delete > 0 {
			d.Ops[index-1] = Op{Delete: lastOp.Delete + newOp.Delete}
			return d
		}
		// It does not matter whether we insert before or after deleting at
		// the same index, so always insert first.
		if lastOp.Delete > 0 && newOp.Insert != nil {
			index--
			if index == 0 {
				d.Ops = append([]Op{newOp}, d.Ops...)
				return d
			}
			lastOp = d.Ops[index-1]
		}
		if attributesEqual(newOp.Attributes, lastOp.Attributes) {
			newText, newIsText := newOp.Insert.(string)
			lastText, lastIsText := lastOp.Insert.(string)
			if newIsText && lastIsText {
				merged := Op{Insert: concatText(lastText, newText)}
				if newOp.Attributes != nil {
					merged.Attributes = newOp.Attributes
				}
				d.Ops[index-1] = merged
				return d
			}
			if n, l := newOp.retainCount(), lastOp.retainCount(); n >= 0 && l >= 0 {
				merged := Op{Retain: l + n}
				if newOp.Attributes != nil {
					merged.Attributes = newOp.Attributes
				}
				d.Ops[index-1] = merged
				return d
			}
		}
	}
	if index == len(d.Ops) {
		d.Ops = append(d.Ops, newOp)
	} else {
		d.Ops = append(d.Ops, Op{})
		copy(d.Ops[index+1:], d.Ops[index:])
		d.Ops[index] = newOp
	}
	return d
}

// Chop removes a plain retain at the end (it changes nothing).
func (d *Delta) Chop() *Delta {
	if n := len(d.Ops); n > 0 {
		last := d.Ops[n-1]
		if last.retainCount() >= 0 && last.Attributes == nil {
			d.Ops = d.Ops[:n-1]
		}
	}
	return d
}

// ---------------------------------------------------------------- reading

// Length is the total length of all ops.
func (d *Delta) Length() int {
	n := 0
	for _, op := range d.Ops {
		n += op.Length()
	}
	return n
}

// ChangeLength is how much the document's length changes: inserted minus
// deleted.
func (d *Delta) ChangeLength() int {
	n := 0
	for _, op := range d.Ops {
		if op.insertTruthy() && op.kind() == "insert" {
			n += op.Length()
		} else if op.Delete > 0 {
			n -= op.Delete
		}
	}
	return n
}

// Slice returns the ops between two positions; an end below 0 means the end
// of the delta.
func (d *Delta) Slice(start, end int) *Delta {
	if end < 0 {
		end = inf
	}
	var ops []Op
	iter := newIterator(d.Ops)
	index := 0
	for index < end && iter.hasNext() {
		var nextOp Op
		if index < start {
			nextOp = iter.next(start - index)
		} else {
			nextOp = iter.next(end - index)
			ops = append(ops, nextOp)
		}
		index += nextOp.Length()
	}
	return &Delta{Ops: ops}
}

// Concat returns this delta's ops followed by other's.
func (d *Delta) Concat(other *Delta) *Delta {
	delta := &Delta{Ops: append([]Op(nil), d.Ops...)}
	if len(other.Ops) > 0 {
		delta.push(other.Ops[0], true)
		delta.Ops = append(delta.Ops, other.Ops[1:]...)
	}
	return delta
}

// EachLine calls fn for each line of a document: line holds the line's ops
// and attributes its own (block) attributes, from its newline (empty when it
// has none). Return false from fn to stop. newline is "\n" when empty.
func (d *Delta) EachLine(fn func(line *Delta, attributes AttributeMap, index int) bool, newline string) {
	if newline == "" {
		newline = "\n"
	}
	unitNewline := toUTF16(newline)
	iter := newIterator(d.Ops)
	line := &Delta{}
	i := 0
	for iter.hasNext() {
		if iter.peekType() != "insert" {
			return
		}
		thisOp, _ := iter.peek()
		start := thisOp.Length() - iter.peekLength()
		index := -1
		if s, ok := thisOp.Insert.(string); ok {
			found := indexOfUnits(toUTF16(s), unitNewline, start)
			index = found - start
			if found < 0 {
				index = -1
			}
		}
		switch {
		case index < 0:
			line.push(iter.next(0), true)
		case index > 0:
			line.push(iter.next(index), true)
		default:
			attributes := iter.next(1).Attributes
			if attributes == nil {
				attributes = AttributeMap{}
			}
			if !fn(line, attributes, i) {
				return
			}
			i++
			line = &Delta{}
		}
	}
	if line.Length() > 0 {
		fn(line, AttributeMap{}, i)
	}
}

// ---------------------------------------------------------------- operations

// Compose returns this change followed by other, as one change. Composing a
// document with a change gives the changed document.
func (d *Delta) Compose(other *Delta) (*Delta, error) {
	thisIter := newIterator(d.Ops)
	otherIter := newIterator(other.Ops)
	var ops []Op
	if firstOther, ok := otherIter.peek(); ok && firstOther.retainCount() >= 0 && firstOther.Attributes == nil {
		firstLeft := firstOther.retainCount()
		for thisIter.peekType() == "insert" && thisIter.peekLength() <= firstLeft {
			firstLeft -= thisIter.peekLength()
			ops = append(ops, thisIter.next(0))
		}
		if firstOther.retainCount()-firstLeft > 0 {
			otherIter.next(firstOther.retainCount() - firstLeft)
		}
	}
	delta := &Delta{Ops: ops}
	for thisIter.hasNext() || otherIter.hasNext() {
		switch {
		case otherIter.peekType() == "insert":
			delta.push(otherIter.next(0), true)
		case thisIter.peekType() == "delete":
			delta.push(thisIter.next(0), true)
		default:
			length := min(thisIter.peekLength(), otherIter.peekLength())
			thisOp := thisIter.next(length)
			otherOp := otherIter.next(length)
			if otherOp.retainCount() > 0 || otherOp.retainEmbed() != nil {
				var newOp Op
				switch {
				case thisOp.retainCount() >= 0:
					if otherOp.retainCount() >= 0 {
						newOp.Retain = length
					} else {
						newOp.Retain = otherOp.Retain
					}
				case otherOp.retainCount() >= 0:
					if thisOp.Retain == nil {
						newOp.Insert = thisOp.Insert
					} else {
						newOp.Retain = thisOp.Retain
					}
				default:
					isRetain := thisOp.Retain != nil
					data, present := thisOp.Insert, thisOp.kind() == "insert"
					if isRetain {
						data, present = thisOp.Retain, true
					}
					embedType, thisData, otherData, err := embedTypeAndData(data, present, otherOp.Retain, true)
					if err != nil {
						return nil, err
					}
					handler, err := getHandler(embedType)
					if err != nil {
						return nil, err
					}
					composed := map[string]any{embedType: normalize(handler.Compose(thisData, otherData, isRetain))}
					if isRetain {
						newOp.Retain = composed
					} else {
						newOp.Insert = composed
					}
				}
				// Keep nil when composing with a retain, drop it for inserts.
				if attributes := ComposeAttributes(thisOp.Attributes, otherOp.Attributes, thisOp.retainCount() >= 0); attributes != nil {
					newOp.Attributes = attributes
				}
				delta.push(newOp, true)
				// Shortcut when the rest of other is just retain.
				if !otherIter.hasNext() && delta.Ops[len(delta.Ops)-1].equal(newOp) {
					rest := &Delta{Ops: thisIter.rest()}
					return delta.Concat(rest).Chop(), nil
				}
			} else if otherOp.Delete > 0 && (thisOp.retainCount() >= 0 || thisOp.retainEmbed() != nil) {
				// Other op should be a delete; we could be an insert or a
				// retain. An insert followed by a delete cancels out.
				delta.push(otherOp, true)
			}
		}
	}
	return delta.Chop(), nil
}

// Diff returns the change that turns this document into other. Both must be
// documents (inserts only).
func (d *Delta) Diff(other *Delta) (*Delta, error) { return d.DiffWithCursor(other, nil) }

// DiffWithCursor is Diff with a hint for the text diff: where the user's
// cursor or selection was (see Cursor), so the change it finds is the edit
// the user most likely made.
func (d *Delta) DiffWithCursor(other *Delta, cursor *Cursor) (*Delta, error) {
	if d == other {
		return &Delta{}, nil
	}
	text1, err := textOf(d.Ops, "with")
	if err != nil {
		return nil, err
	}
	text2, err := textOf(other.Ops, "on")
	if err != nil {
		return nil, err
	}
	diffResult, err := diffUnits(text1, text2, cursor, true)
	if err != nil {
		return nil, err
	}
	retDelta := &Delta{}
	thisIter := newIterator(d.Ops)
	otherIter := newIterator(other.Ops)
	for _, component := range diffResult {
		length := ulen(component.text)
		for length > 0 {
			opLength := 0
			switch component.op {
			case DiffInsert:
				opLength = min(otherIter.peekLength(), length)
				retDelta.push(otherIter.next(opLength), true)
			case DiffDelete:
				opLength = min(length, thisIter.peekLength())
				thisIter.next(opLength)
				retDelta.Delete(opLength)
			case DiffEqual:
				opLength = min(thisIter.peekLength(), otherIter.peekLength(), length)
				thisOp := thisIter.next(opLength)
				otherOp := otherIter.next(opLength)
				if deepEqual(thisOp.Insert, otherOp.Insert) {
					retDelta.Retain(opLength, DiffAttributes(thisOp.Attributes, otherOp.Attributes))
				} else {
					retDelta.push(otherOp, true).Delete(opLength)
				}
			}
			length -= opLength
		}
	}
	return retDelta.Chop(), nil
}

func textOf(ops []Op, prep string) (string, error) {
	var b strings.Builder
	for _, op := range ops {
		if op.kind() != "insert" || op.Insert == nil {
			return "", &Error{"diff() called " + prep + " non-document"}
		}
		if s, ok := op.Insert.(string); ok {
			b.WriteString(toUnits(s))
		} else {
			b.WriteString("\x00\x00")
		}
	}
	return b.String(), nil
}

// Invert returns the change that undoes this one, given the document (base)
// it was applied to.
func (d *Delta) Invert(base *Delta) (*Delta, error) {
	inverted := &Delta{}
	baseIndex := 0
	for _, op := range d.Ops {
		retainCount := op.retainCount()
		switch {
		case op.kind() == "insert" && op.insertTruthy():
			inverted.Delete(op.Length())
		case retainCount >= 0 && op.Attributes == nil:
			inverted.Retain(retainCount, nil)
			baseIndex += retainCount
		case op.Delete > 0 || retainCount >= 0:
			length := op.Delete
			if length <= 0 {
				length = retainCount
			}
			for _, baseOp := range base.Slice(baseIndex, baseIndex+length).Ops {
				if op.Delete > 0 {
					inverted.push(baseOp, true)
				} else if retainCount > 0 && op.Attributes != nil {
					inverted.Retain(baseOp.Length(), InvertAttributes(op.Attributes, baseOp.Attributes))
				}
			}
			baseIndex += length
		case op.retainEmbed() != nil:
			baseOp := newIterator(base.Slice(baseIndex, baseIndex+1).Ops).next(0)
			embedType, opData, baseData, err := embedTypeAndData(op.Retain, true, baseOp.Insert, baseOp.kind() == "insert")
			if err != nil {
				return nil, err
			}
			handler, err := getHandler(embedType)
			if err != nil {
				return nil, err
			}
			inverted.RetainEmbed(map[string]any{embedType: normalize(handler.Invert(opData, baseData))},
				InvertAttributes(op.Attributes, baseOp.Attributes))
			baseIndex++
		}
	}
	return inverted.Chop(), nil
}

// Transform changes other to apply after this delta: both were made against
// the same document. With priority, this delta is taken to have happened
// first, so its inserts come first and its attributes win.
func (d *Delta) Transform(other *Delta, priority bool) (*Delta, error) {
	thisIter := newIterator(d.Ops)
	otherIter := newIterator(other.Ops)
	delta := &Delta{}
	for thisIter.hasNext() || otherIter.hasNext() {
		switch {
		case thisIter.peekType() == "insert" && (priority || otherIter.peekType() != "insert"):
			delta.Retain(thisIter.next(0).Length(), nil)
		case otherIter.peekType() == "insert":
			delta.push(otherIter.next(0), true)
		default:
			length := min(thisIter.peekLength(), otherIter.peekLength())
			thisOp := thisIter.next(length)
			otherOp := otherIter.next(length)
			if thisOp.Delete > 0 {
				// Our delete makes their delete redundant or removes their retain.
				continue
			}
			if otherOp.Delete > 0 {
				delta.push(otherOp, true)
				continue
			}
			thisData := thisOp.retainEmbed()
			otherData := otherOp.retainEmbed()
			var transformed any = length
			if otherData != nil {
				transformed = otherData
			}
			if thisData != nil && otherData != nil {
				embedType, hasThis := firstKey(thisData)
				otherType, hasOther := firstKey(otherData)
				if hasThis == hasOther && embedType == otherType {
					if !hasThis {
						embedType = "undefined" // Object.keys({})[0] in JavaScript
					}
					handler, err := getHandler(embedType)
					if err != nil {
						return nil, err
					}
					transformed = map[string]any{embedType: normalize(handler.Transform(thisData[embedType], otherData[embedType], priority))}
				}
			}
			// We retain either their retain or insert.
			attributes := TransformAttributes(thisOp.Attributes, otherOp.Attributes, priority)
			if n, ok := transformed.(int); ok {
				delta.Retain(n, attributes)
			} else {
				delta.RetainEmbed(transformed.(map[string]any), attributes)
			}
		}
	}
	return delta.Chop(), nil
}

// TransformPosition returns where position index ends up after this change.
// With priority, an insert right at index goes after it.
func (d *Delta) TransformPosition(index int, priority bool) int {
	iter := newIterator(d.Ops)
	offset := 0
	for iter.hasNext() && offset <= index {
		length := iter.peekLength()
		nextType := iter.peekType()
		iter.next(0)
		if nextType == "delete" {
			index -= min(length, index-offset)
			continue
		}
		if nextType == "insert" && (offset < index || !priority) {
			index += length
		}
		offset += length
	}
	return index
}
