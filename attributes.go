package quilldelta

// AttributeMap is the formatting of text or an embed, such as
// {"bold": true, "link": "https://..."}. In a retain, a nil value removes
// that attribute.
type AttributeMap map[string]any

// Attrs makes an AttributeMap from key, value pairs:
// Attrs("bold", true, "color", "red").
func Attrs(pairs ...any) AttributeMap {
	m := AttributeMap{}
	for i := 0; i+1 < len(pairs); i += 2 {
		key, _ := pairs[i].(string)
		m[key] = normalize(pairs[i+1])
	}
	return m
}

// Clone is a deep copy.
func (a AttributeMap) Clone() AttributeMap {
	if a == nil {
		return nil
	}
	out := make(AttributeMap, len(a))
	for k, v := range a {
		out[k] = clone(v)
	}
	return out
}

func attributesEqual(a, b AttributeMap) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	return deepEqual(map[string]any(a), map[string]any(b))
}

func orNil(m AttributeMap) AttributeMap {
	if len(m) == 0 {
		return nil
	}
	return m
}

// ComposeAttributes returns the attributes after applying b on top of a. With
// keepNull, nil values in b stay (they still remove an attribute later);
// otherwise they are dropped. It returns nil when nothing is left.
func ComposeAttributes(a, b AttributeMap, keepNull bool) AttributeMap {
	attributes := b.Clone()
	if attributes == nil {
		attributes = AttributeMap{}
	}
	if !keepNull {
		for k, v := range attributes {
			if v == nil {
				delete(attributes, k)
			}
		}
	}
	for k, v := range a {
		if _, inB := b[k]; !inB {
			attributes[k] = v
		}
	}
	return orNil(attributes)
}

// DiffAttributes returns the attribute changes that turn a into b (nil for an
// attribute to remove), or nil when they are the same.
func DiffAttributes(a, b AttributeMap) AttributeMap {
	attributes := AttributeMap{}
	for k, av := range a {
		bv, inB := b[k]
		if !inB || !deepEqual(av, bv) {
			attributes[k] = bv
		}
	}
	for k, bv := range b {
		av, inA := a[k]
		if !inA || !deepEqual(av, bv) {
			attributes[k] = bv
		}
	}
	return orNil(attributes)
}

// InvertAttributes returns the attribute change that undoes attr on top of
// base (never nil).
func InvertAttributes(attr, base AttributeMap) AttributeMap {
	memo := AttributeMap{}
	for k, bv := range base {
		av, inAttr := attr[k]
		if inAttr && !strictEqual(bv, av) {
			memo[k] = bv
		}
	}
	for k := range attr {
		if _, inBase := base[k]; !inBase {
			memo[k] = nil
		}
	}
	return memo
}

// TransformAttributes returns b's attribute changes made to apply after a's.
// With priority, a happened first and wins where both set an attribute.
func TransformAttributes(a, b AttributeMap, priority bool) AttributeMap {
	if a == nil {
		return b
	}
	if b == nil {
		return nil
	}
	if !priority {
		return b
	}
	attributes := AttributeMap{}
	for k, v := range b {
		if _, inA := a[k]; !inA {
			attributes[k] = v
		}
	}
	return orNil(attributes)
}
