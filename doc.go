// Package quilldelta is Quill's Delta format for Go: compose, transform, diff
// and invert the rich text changes that Quill editors send, with the same
// results as quill-delta 5.1.0, the library Quill 2 uses in the browser.
//
// A Delta is a list of ops. A document is a delta of inserts only:
//
//	doc := new(quilldelta.Delta).
//		Insert("Hello ", nil).
//		Insert("world", quilldelta.Attrs("bold", true)).
//		Insert("\n", nil)
//
// A change is a delta of inserts, retains and deletes, measured from the start
// of the document. Compose applies a change (or joins two changes), Transform
// moves a change past another one made at the same time, Diff finds the change
// between two documents and Invert gives the change that undoes another.
//
// Lengths and positions count UTF-16 code units, as JavaScript does, so an
// index from the browser (a cursor, a selection, a retain) means the same in
// Go: "😀" has length 2. Deltas read and write the same JSON as quill-delta,
// with encoding/json or FromJSON.
//
// Embeds (images, videos, formulas) are maps with one key, the embed type,
// such as {"image": "cat.png"}. To change an embed in place, as Quill does for
// tables, register an EmbedHandler for its type with RegisterEmbed.
//
// Compose, Transform, Diff, Invert, Slice and Concat do not change their
// arguments and return new deltas, which may share embed and attribute maps
// with them (as in JavaScript); use Clone before changing such a map in place.
// Reading deltas from several goroutines at once is safe; changing one is not.
package quilldelta
