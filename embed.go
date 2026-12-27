package quilldelta

import (
	"fmt"
	"sync"
)

// EmbedHandler says how to compose, invert and transform changes to embeds of
// one type, so those embeds can be changed in place by a retain such as
// {"retain": {"table": change}}, as Quill does for tables. a and b are the
// values under the embed type key.
type EmbedHandler interface {
	Compose(a, b any, keepNull bool) any
	Invert(a, b any) any
	Transform(a, b any, priority bool) any
}

var (
	handlersMu sync.RWMutex
	handlers   = map[string]EmbedHandler{}
)

// RegisterEmbed registers the handler for an embed type, for every Delta in
// the program (as quill-delta's Delta.registerEmbed does).
func RegisterEmbed(embedType string, handler EmbedHandler) {
	handlersMu.Lock()
	defer handlersMu.Unlock()
	handlers[embedType] = handler
}

// UnregisterEmbed removes the handler for an embed type.
func UnregisterEmbed(embedType string) {
	handlersMu.Lock()
	defer handlersMu.Unlock()
	delete(handlers, embedType)
}

func getHandler(embedType string) (EmbedHandler, error) {
	handlersMu.RLock()
	defer handlersMu.RUnlock()
	h, ok := handlers[embedType]
	if !ok {
		return nil, &Error{fmt.Sprintf("no handlers for embed type %q", embedType)}
	}
	return h, nil
}

// Error is returned when a change cannot be applied, with the same message
// quill-delta throws, such as "cannot retain a string" (an embed change aimed
// at text) or "embed types not matched: image != video".
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

// embedTypeAndData is quill-delta's getEmbedTypeAndData.
func embedTypeAndData(a any, aPresent bool, b any, bPresent bool) (string, any, any, error) {
	ma, okA := asMap(a)
	if !okA || !aPresent {
		return "", nil, nil, &Error{"cannot retain a " + typeOf(a, aPresent)}
	}
	mb, okB := asMap(b)
	if !okB || !bPresent {
		return "", nil, nil, &Error{"cannot retain a " + typeOf(b, bPresent)}
	}
	embedType, hasA := firstKey(ma)
	otherType, hasB := firstKey(mb)
	if !hasA || embedType == "" || !hasB || embedType != otherType {
		at, bt := "undefined", "undefined"
		if hasA {
			at = embedType
		}
		if hasB {
			bt = otherType
		}
		return "", nil, nil, &Error{fmt.Sprintf("embed types not matched: %s != %s", at, bt)}
	}
	return embedType, ma[embedType], mb[embedType], nil
}
