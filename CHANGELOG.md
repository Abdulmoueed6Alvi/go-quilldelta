# Changelog

## 0.1.0 (not released yet)

- First version: Delta with insert, retain, delete, push, chop, compose, transform,
  transformPosition, diff (with cursor hints), invert, slice, concat, length,
  changeLength and eachLine, the same as quill-delta 5.1.0.
- Attribute functions (compose, diff, invert, transform) and embed handlers for
  changing embeds in place.
- DiffText: a port of fast-diff 1.3.0, the text diff Diff uses.
- JSON in and out with encoding/json or FromJSON, UTF-16 lengths as in JavaScript.
