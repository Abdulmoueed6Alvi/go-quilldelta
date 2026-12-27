package quilldelta

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Values inside a delta (embeds and attribute values) are JSON-like: nil,
// bool, numbers (float64 after ParseJSON; Go ints work too), string,
// []any and map[string]any.

// number returns the value of any Go number type (and json.Number).
func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

// isObject is JavaScript's typeof v === "object" && v !== null for the
// JSON-like values (arrays included, as in JavaScript).
func isObject(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		return x != nil
	case AttributeMap:
		return x != nil
	case []any:
		return true
	}
	return false
}

// asMap gives the map behind an embed or attribute value.
func asMap(v any) (map[string]any, bool) {
	switch x := v.(type) {
	case map[string]any:
		return x, x != nil
	case AttributeMap:
		return map[string]any(x), x != nil
	}
	return nil, false
}

// typeOf is JavaScript's typeof for these values.
func typeOf(v any, present bool) string {
	if !present {
		return "undefined"
	}
	if v == nil {
		return "object"
	}
	if _, ok := number(v); ok {
		return "number"
	}
	switch v.(type) {
	case string:
		return "string"
	case bool:
		return "boolean"
	}
	return "object"
}

// deepEqual is lodash's isEqual for JSON-like values: objects by their keys
// and values (in any order), arrays item by item, numbers by value.
func deepEqual(a, b any) bool {
	if fa, ok := number(a); ok {
		fb, ok := number(b)
		if !ok {
			return false
		}
		return fa == fb || (math.IsNaN(fa) && math.IsNaN(fb))
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !deepEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	if ma, ok := asMap(a); ok {
		mb, ok := asMap(b)
		if !ok || len(ma) != len(mb) {
			return false
		}
		for k, va := range ma {
			vb, ok := mb[k]
			if !ok || !deepEqual(va, vb) {
				return false
			}
		}
		return true
	}
	if _, ok := asMap(b); ok {
		return false
	}
	return reflect.DeepEqual(a, b)
}

// strictEqual is JavaScript's ===: primitives by value, objects and arrays by
// identity.
func strictEqual(a, b any) bool {
	if fa, ok := number(a); ok {
		fb, ok := number(b)
		return ok && fa == fb
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		return ok && len(x) > 0 && len(x) == len(y) && &x[0] == &y[0]
	}
	if ma, ok := asMap(a); ok {
		mb, ok := asMap(b)
		return ok && reflect.ValueOf(ma).UnsafePointer() == reflect.ValueOf(mb).UnsafePointer()
	}
	return false
}

// clone is lodash's cloneDeep for JSON-like values.
func clone(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if x == nil {
			return x
		}
		m := make(map[string]any, len(x))
		for k, item := range x {
			m[k] = clone(item)
		}
		return m
	case AttributeMap:
		return x.Clone()
	case []any:
		if x == nil {
			return x
		}
		s := make([]any, len(x))
		for i, item := range x {
			s[i] = clone(item)
		}
		return s
	}
	return v
}

// normalize turns Go values a user may pass (other map and slice types,
// structs through encoding/json) into the JSON-like values used inside.
func normalize(v any) any {
	switch x := v.(type) {
	case nil, bool, string, float64:
		return v
	case map[string]any:
		if x == nil || isPlain(x) {
			return v
		}
		m := make(map[string]any, len(x))
		for k, item := range x {
			m[k] = normalize(item)
		}
		return m
	case AttributeMap:
		if x == nil || isPlain(map[string]any(x)) {
			return v
		}
		m := make(AttributeMap, len(x))
		for k, item := range x {
			m[k] = normalize(item)
		}
		return m
	case []any:
		if x == nil || isPlain(x) {
			return v
		}
		s := make([]any, len(x))
		for i, item := range x {
			s[i] = normalize(item)
		}
		return s
	}
	if _, ok := number(v); ok {
		return v
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() == reflect.String {
			m := make(map[string]any, rv.Len())
			iter := rv.MapRange()
			for iter.Next() {
				m[iter.Key().String()] = normalize(iter.Value().Interface())
			}
			return m
		}
	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() == reflect.Uint8 {
			break
		}
		s := make([]any, rv.Len())
		for i := range s {
			s[i] = normalize(rv.Index(i).Interface())
		}
		return s
	case reflect.Pointer:
		if rv.IsNil() {
			return nil
		}
	}
	if d, ok := v.(*Delta); ok {
		return d.value()
	}
	if d, ok := v.(Delta); ok {
		return d.value()
	}
	// Anything else goes through encoding/json once.
	data, err := json.Marshal(v)
	if err != nil {
		return v
	}
	out, err := parseJSON(data)
	if err != nil {
		return v
	}
	return out
}

// isPlain reports whether a map or slice holds only JSON-like values all the
// way down, so normalize can return it as it is.
func isPlain(v any) bool {
	switch x := v.(type) {
	case nil, bool, string, float64:
		return true
	case map[string]any:
		for _, item := range x {
			if !isPlain(item) {
				return false
			}
		}
		return true
	case []any:
		for _, item := range x {
			if !isPlain(item) {
				return false
			}
		}
		return true
	}
	return false
}

// ---------------------------------------------------------------- JSON out

// Marshal writes a JSON-like value with object keys in a fixed order (keys
// that look like array indexes first, as JavaScript orders them, then the
// rest sorted), numbers in JavaScript form and lone UTF-16 surrogates as
// \udxxx escapes, as JSON.stringify writes them.
func marshalValue(b *strings.Builder, v any, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("quilldelta: value nested too deeply (or a cycle)")
	}
	if f, ok := number(v); ok {
		b.WriteString(formatNumber(f))
		return nil
	}
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		writeString(b, x)
	case []any:
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := marshalValue(b, item, depth+1); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case Op:
		return marshalValue(b, x.value(), depth)
	case *Delta:
		return marshalValue(b, x.value(), depth)
	default:
		m, ok := asMap(v)
		if !ok {
			return marshalValue(b, normalize(v), depth+1)
		}
		b.WriteByte('{')
		for i, k := range sortedKeys(m) {
			if i > 0 {
				b.WriteByte(',')
			}
			writeString(b, k)
			b.WriteByte(':')
			if err := marshalValue(b, m[k], depth+1); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	}
	return nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return jsKeyOrder(keys)
}

func isArrayIndex(key string) bool {
	if key == "" || len(key) > 10 {
		return false
	}
	if key[0] == '0' && key != "0" {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < '0' || key[i] > '9' {
			return false
		}
	}
	n, err := strconv.ParseUint(key, 10, 64)
	return err == nil && n < 4294967295
}

// jsKeyOrder puts integer-like keys first, ascending, as Object.keys does.
func jsKeyOrder(keys []string) []string {
	var numeric, other []string
	for _, k := range keys {
		if isArrayIndex(k) {
			numeric = append(numeric, k)
		} else {
			other = append(other, k)
		}
	}
	if len(numeric) == 0 {
		return keys
	}
	sort.Slice(numeric, func(i, j int) bool {
		a, _ := strconv.ParseUint(numeric[i], 10, 64)
		b, _ := strconv.ParseUint(numeric[j], 10, 64)
		return a < b
	})
	return append(numeric, other...)
}

// firstKey is Object.keys(v)[0] for an embed object.
func firstKey(m map[string]any) (string, bool) {
	if len(m) == 0 {
		return "", false
	}
	return sortedKeys(m)[0], true
}

// ---------------------------------------------------------------- text

// Insert text is a Go string. Lengths and positions count UTF-16 code units,
// as JavaScript's do ("😀" has length 2), and cutting text in the middle of a
// surrogate pair keeps each half as a lone surrogate (WTF-8 bytes), as
// JavaScript does.

// textLength is a string's length in UTF-16 code units.
func textLength(s string) int {
	n := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			n++
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			if isWTF8Surrogate(s, i) {
				size = 3
			}
			n++
		case r > 0xFFFF:
			n += 2
		default:
			n++
		}
		i += size
	}
	return n
}

func isWTF8Surrogate(s string, i int) bool {
	return i+2 < len(s) && s[i] == 0xED && s[i+1] >= 0xA0 && s[i+1] <= 0xBF && s[i+2] >= 0x80 && s[i+2] <= 0xBF
}

// toUTF16 converts a string (WTF-8 lone surrogates included) to UTF-16 units.
func toUTF16(s string) []uint16 {
	out := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			out = append(out, uint16(c))
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			if isWTF8Surrogate(s, i) {
				out = append(out, uint16(0xD000|int(s[i+1]&0x3F)<<6|int(s[i+2]&0x3F)))
				i += 3
				continue
			}
			out = append(out, 0xFFFD)
			i++
			continue
		}
		if r > 0xFFFF {
			r1, r2 := utf16.EncodeRune(r)
			out = append(out, uint16(r1), uint16(r2))
		} else {
			out = append(out, uint16(r))
		}
		i += size
	}
	return out
}

// fromUTF16 converts UTF-16 units back, keeping lone surrogates as WTF-8.
func fromUTF16(u []uint16) string {
	b := make([]byte, 0, len(u))
	for i := 0; i < len(u); i++ {
		c := rune(u[i])
		if c < utf8.RuneSelf {
			b = append(b, byte(c))
			continue
		}
		if c >= 0xD800 && c <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			b = utf8.AppendRune(b, utf16.DecodeRune(c, rune(u[i+1])))
			i++
			continue
		}
		if c >= 0xD800 && c <= 0xDFFF {
			b = append(b, 0xED, byte(0x80|(c>>6)&0x3F), byte(0x80|c&0x3F))
			continue
		}
		b = utf8.AppendRune(b, c)
	}
	return string(b)
}

// isASCII reports whether every byte is below 0x80 (then units are bytes).
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// substr is JavaScript's s.substr(start, length) for 0 <= start.
func substr(s string, start, length int) string {
	if isASCII(s) {
		if start >= len(s) || length <= 0 {
			return ""
		}
		end := start + length
		if end > len(s) || end < start {
			end = len(s)
		}
		return s[start:end]
	}
	u := toUTF16(s)
	if start >= len(u) || length <= 0 {
		return ""
	}
	end := start + length
	if end > len(u) || end < start {
		end = len(u)
	}
	return fromUTF16(u[start:end])
}

// concatText is JavaScript's a + b: two halves of a surrogate pair join into
// one character again.
func concatText(a, b string) string {
	if len(a) >= 3 && len(b) >= 3 && a[len(a)-3] == 0xED && a[len(a)-2] >= 0xA0 && a[len(a)-2] <= 0xAF &&
		b[0] == 0xED && b[1] >= 0xB0 && b[1] <= 0xBF {
		return a[:len(a)-3] + fromUTF16(append(toUTF16(a[len(a)-3:]), toUTF16(b[:3])...)) + b[3:]
	}
	return a + b
}

// indexOfUnits is JavaScript's s.indexOf(sub, from) in UTF-16 units.
func indexOfUnits(s, sub []uint16, from int) int {
	if from < 0 {
		from = 0
	}
	if from > len(s) {
		from = len(s)
	}
	if len(sub) == 0 {
		return from
	}
outer:
	for i := from; i+len(sub) <= len(s); i++ {
		for j := range sub {
			if s[i+j] != sub[j] {
				continue outer
			}
		}
		return i
	}
	return -1
}
