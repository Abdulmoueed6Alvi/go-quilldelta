package quilldelta

// opIterator walks a list of ops, handing out pieces of a given length.
type opIterator struct {
	ops    []Op
	index  int
	offset int
}

func newIterator(ops []Op) *opIterator { return &opIterator{ops: ops} }

func (it *opIterator) hasNext() bool { return it.peekLength() < inf }

// next returns the next op, or its next length units (length 0 means all).
func (it *opIterator) next(length int) Op {
	if length <= 0 {
		length = inf
	}
	if it.index >= len(it.ops) {
		return Op{Retain: inf}
	}
	nextOp := it.ops[it.index]
	offset := it.offset
	opLength := nextOp.Length()
	if length >= opLength-offset {
		length = opLength - offset
		it.index++
		it.offset = 0
	} else {
		it.offset += length
	}
	if nextOp.Delete > 0 {
		return Op{Delete: length}
	}
	var retOp Op
	if nextOp.Attributes != nil {
		retOp.Attributes = nextOp.Attributes
	}
	switch {
	case nextOp.retainCount() >= 0:
		retOp.Retain = length
	case nextOp.retainEmbed() != nil:
		retOp.Retain = nextOp.Retain
	default:
		if s, ok := nextOp.Insert.(string); ok {
			retOp.Insert = substr(s, offset, length)
		} else {
			retOp.Insert = nextOp.Insert
		}
	}
	return retOp
}

func (it *opIterator) peek() (Op, bool) {
	if it.index >= len(it.ops) {
		return Op{}, false
	}
	return it.ops[it.index], true
}

func (it *opIterator) peekLength() int {
	if it.index >= len(it.ops) {
		return inf
	}
	return it.ops[it.index].Length() - it.offset
}

func (it *opIterator) peekType() string {
	if it.index >= len(it.ops) {
		return "retain"
	}
	return it.ops[it.index].kind()
}

func (it *opIterator) rest() []Op {
	if !it.hasNext() {
		return nil
	}
	if it.offset == 0 {
		return append([]Op(nil), it.ops[it.index:]...)
	}
	offset, index := it.offset, it.index
	next := it.next(0)
	rest := append([]Op{next}, it.ops[it.index:]...)
	it.offset, it.index = offset, index
	return rest
}
