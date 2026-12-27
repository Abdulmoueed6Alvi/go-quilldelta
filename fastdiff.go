// This file is a Go port of fast-diff 1.3.0 (https://github.com/jhchen/fast-diff),
// which is a cut-down copy of Neil Fraser's diff-match-patch. Both are under the
// Apache License 2.0:
//
//   Copyright 2006 Google Inc.
//   Licensed under the Apache License, Version 2.0 (the "License");
//   you may not use this file except in compliance with the License.
//   You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
//   Unless required by applicable law or agreed to in writing, software
//   distributed under the License is distributed on an "AS IS" BASIS,
//   WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//   See the License for the specific language governing permissions and
//   limitations under the License.
//
// Changed for Go: text is worked on "in units", a Go string holding two bytes
// (big-endian) per UTF-16 code unit, so every index and length is the same as
// fast-diff's in JavaScript.

package quilldelta

import (
	"errors"
	"strings"
)

// The kinds of a TextDiff.
const (
	DiffDelete = -1
	DiffEqual  = 0
	DiffInsert = 1
)

// TextDiff is one piece of a text diff: Op is DiffDelete, DiffEqual or
// DiffInsert.
type TextDiff struct {
	Op   int
	Text string
}

// Range is a selection in a text: Index and Length in UTF-16 code units.
type Range struct {
	Index  int
	Length int
}

// Cursor tells the text diff where the user's cursor or selection was, so it
// picks the edit the user most likely made ("aaa" -> "aaaa" right after the
// cursor). OldRange is the selection in the old text; NewRange, if not nil,
// in the new text.
type Cursor struct {
	OldRange Range
	NewRange *Range
}

// CursorAt is a Cursor for a caret (no selection) at index in the old text.
func CursorAt(index int) *Cursor { return &Cursor{OldRange: Range{Index: index}} }

// ErrDiffTooDeep is returned when the text diff recurses without end, which
// fast-diff does on some texts that split a surrogate pair (half an emoji);
// JavaScript throws a RangeError there.
var ErrDiffTooDeep = errors.New("quilldelta: text diff failed: maximum recursion depth exceeded")

// errCleanup stands for the TypeError fast-diff's semantic cleanup can throw
// on some inputs ("Cannot set properties of undefined").
var errCleanup = errors.New("quilldelta: text diff failed: cannot set properties of undefined")

// DiffText is the text diff Diff uses: fast-diff 1.3.0's diff(text1, text2,
// cursor, cleanup), with the same results. Indexes are in UTF-16 code units.
func DiffText(text1, text2 string, cursor *Cursor, cleanup bool) ([]TextDiff, error) {
	result, err := diffUnits(toUnits(text1), toUnits(text2), cursor, cleanup)
	if err != nil {
		return nil, err
	}
	out := make([]TextDiff, len(result))
	for i, d := range result {
		out[i] = TextDiff{Op: d.op, Text: fromUnits(d.text)}
	}
	return out, nil
}

type udiff struct {
	op   int
	text string // in units
}

func toUnits(s string) string {
	u := toUTF16(s)
	b := make([]byte, 2*len(u))
	for i, c := range u {
		b[2*i] = byte(c >> 8)
		b[2*i+1] = byte(c)
	}
	return string(b)
}

func fromUnits(s string) string {
	u := make([]uint16, len(s)/2)
	for i := range u {
		u[i] = uint16(s[2*i])<<8 | uint16(s[2*i+1])
	}
	return fromUTF16(u)
}

const fdMaxDepth = 2000

type fastDiff struct {
	depth int
}

func diffUnits(text1, text2 string, cursor *Cursor, cleanup bool) (diffs []udiff, err error) {
	f := &fastDiff{}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok && (e == ErrDiffTooDeep || e == errCleanup) {
				diffs, err = nil, e
				return
			}
			panic(r)
		}
	}()
	return f.main(text1, text2, cursor, cleanup, true), nil
}

// ---------------------------------------------------------------- units

func ulen(s string) int { return len(s) >> 1 }

func unitAt(s string, i int) int {
	if i < 0 || 2*i >= len(s) {
		return -1
	}
	return int(s[2*i])<<8 | int(s[2*i+1])
}

// usub is JavaScript's substring: negative indexes count as 0, swapped when
// reversed.
func usub(s string, start int, end ...int) string {
	n := ulen(s)
	start = max(0, min(start, n))
	e := n
	if len(end) > 0 {
		e = max(0, min(end[0], n))
	}
	if start > e {
		start, e = e, start
	}
	return s[2*start : 2*e]
}

// uslice is JavaScript's slice (negative indexes count from the end).
func uslice(s string, start int, end ...int) string {
	n := ulen(s)
	if start < 0 {
		start = max(n+start, 0)
	} else {
		start = min(start, n)
	}
	e := n
	if len(end) > 0 {
		if end[0] < 0 {
			e = max(n+end[0], 0)
		} else {
			e = min(end[0], n)
		}
	}
	if start >= e {
		return ""
	}
	return s[2*start : 2*e]
}

func head(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if 2*n > len(s) {
		return s
	}
	return s[:2*n]
}

func tail(s string, i int) string {
	if i >= ulen(s) {
		return ""
	}
	return s[2*max(0, i):]
}

// find is indexOf in code units.
func find(s, pattern string, from int) int {
	if from > ulen(s) {
		return -1
	}
	from = max(0, from)
	if pattern == "" {
		return from
	}
	pos := 2 * from
	for pos <= len(s) {
		found := strings.Index(s[pos:], pattern)
		if found < 0 {
			return -1
		}
		found += pos
		if found&1 == 0 {
			return found >> 1
		}
		pos = found + 1
	}
	return -1
}

func isPairStart(s string, i int) bool {
	u := unitAt(s, i)
	return u >= 0xD800 && u <= 0xDBFF
}

func isPairEnd(s string, i int) bool {
	u := unitAt(s, i)
	return u >= 0xDC00 && u <= 0xDFFF
}

// ---------------------------------------------------------------- algorithm

func (f *fastDiff) main(text1, text2 string, cursor *Cursor, cleanup, fixUnicode bool) []udiff {
	if text1 == text2 {
		if text1 == "" {
			return nil
		}
		return []udiff{{DiffEqual, text1}}
	}
	f.depth++
	if f.depth > fdMaxDepth {
		panic(ErrDiffTooDeep)
	}
	defer func() { f.depth-- }()

	if cursor != nil {
		if editdiff := findCursorEditDiff(text1, text2, cursor); editdiff != nil {
			return editdiff
		}
	}

	commonlength := commonPrefix(text1, text2)
	commonprefix := head(text1, commonlength)
	text1 = tail(text1, commonlength)
	text2 = tail(text2, commonlength)

	commonlength = commonSuffix(text1, text2)
	commonsuffix := tail(text1, ulen(text1)-commonlength)
	text1 = head(text1, ulen(text1)-commonlength)
	text2 = head(text2, ulen(text2)-commonlength)

	diffs := f.compute(text1, text2)

	if commonprefix != "" {
		diffs = append([]udiff{{DiffEqual, commonprefix}}, diffs...)
	}
	if commonsuffix != "" {
		diffs = append(diffs, udiff{DiffEqual, commonsuffix})
	}
	diffs = cleanupMerge(diffs, fixUnicode)
	if cleanup {
		diffs = cleanupSemantic(diffs)
	}
	return diffs
}

func (f *fastDiff) compute(text1, text2 string) []udiff {
	if text1 == "" {
		return []udiff{{DiffInsert, text2}}
	}
	if text2 == "" {
		return []udiff{{DiffDelete, text1}}
	}
	len1, len2 := ulen(text1), ulen(text2)
	longtext, shorttext := text2, text1
	if len1 > len2 {
		longtext, shorttext = text1, text2
	}
	if i := find(longtext, shorttext, 0); i != -1 {
		op := DiffInsert
		if len1 > len2 {
			op = DiffDelete
		}
		return []udiff{
			{op, head(longtext, i)},
			{DiffEqual, shorttext},
			{op, tail(longtext, i+ulen(shorttext))},
		}
	}
	if ulen(shorttext) == 1 {
		return []udiff{{DiffDelete, text1}, {DiffInsert, text2}}
	}
	if hm := halfMatch(text1, text2); hm != nil {
		diffsA := f.main(hm[0], hm[2], nil, false, false)
		diffsB := f.main(hm[1], hm[3], nil, false, false)
		out := append(diffsA, udiff{DiffEqual, hm[4]})
		return append(out, diffsB...)
	}
	return f.bisect(text1, text2)
}

func unitsOf(s string) []int {
	out := make([]int, ulen(s))
	for i := range out {
		out[i] = int(s[2*i])<<8 | int(s[2*i+1])
	}
	return out
}

func (f *fastDiff) bisect(text1, text2 string) []udiff {
	a, b := unitsOf(text1), unitsOf(text2)
	text1Length, text2Length := len(a), len(b)
	maxD := (text1Length + text2Length + 1) / 2
	vOffset := maxD
	vLength := 2 * maxD
	v1 := make([]int, vLength)
	v2 := make([]int, vLength)
	for i := range v1 {
		v1[i] = -1
		v2[i] = -1
	}
	v1[vOffset+1] = 0
	v2[vOffset+1] = 0
	delta := text1Length - text2Length
	front := delta%2 != 0
	k1start, k1end, k2start, k2end := 0, 0, 0, 0
	for d := 0; d < maxD; d++ {
		for k1 := -d + k1start; k1 <= d-k1end; k1 += 2 {
			k1Offset := vOffset + k1
			var x1 int
			if k1 == -d || (k1 != d && v1[k1Offset-1] < v1[k1Offset+1]) {
				x1 = v1[k1Offset+1]
			} else {
				x1 = v1[k1Offset-1] + 1
			}
			y1 := x1 - k1
			for x1 < text1Length && y1 < text2Length && a[x1] == b[y1] {
				x1++
				y1++
			}
			v1[k1Offset] = x1
			if x1 > text1Length {
				k1end += 2
			} else if y1 > text2Length {
				k1start += 2
			} else if front {
				k2Offset := vOffset + delta - k1
				if k2Offset >= 0 && k2Offset < vLength && v2[k2Offset] != -1 {
					x2 := text1Length - v2[k2Offset]
					if x1 >= x2 {
						return f.bisectSplit(text1, text2, x1, y1)
					}
				}
			}
		}
		for k2 := -d + k2start; k2 <= d-k2end; k2 += 2 {
			k2Offset := vOffset + k2
			var x2 int
			if k2 == -d || (k2 != d && v2[k2Offset-1] < v2[k2Offset+1]) {
				x2 = v2[k2Offset+1]
			} else {
				x2 = v2[k2Offset-1] + 1
			}
			y2 := x2 - k2
			for x2 < text1Length && y2 < text2Length && a[text1Length-x2-1] == b[text2Length-y2-1] {
				x2++
				y2++
			}
			v2[k2Offset] = x2
			if x2 > text1Length {
				k2end += 2
			} else if y2 > text2Length {
				k2start += 2
			} else if !front {
				k1Offset := vOffset + delta - k2
				if k1Offset >= 0 && k1Offset < vLength && v1[k1Offset] != -1 {
					x1 := v1[k1Offset]
					y1 := vOffset + x1 - k1Offset
					x2 = text1Length - x2
					if x1 >= x2 {
						return f.bisectSplit(text1, text2, x1, y1)
					}
				}
			}
		}
	}
	return []udiff{{DiffDelete, text1}, {DiffInsert, text2}}
}

func (f *fastDiff) bisectSplit(text1, text2 string, x, y int) []udiff {
	diffs := f.main(head(text1, x), head(text2, y), nil, false, false)
	return append(diffs, f.main(tail(text1, x), tail(text2, y), nil, false, false)...)
}

func commonPrefix(text1, text2 string) int {
	if text1 == "" || text2 == "" || unitAt(text1, 0) != unitAt(text2, 0) {
		return 0
	}
	pointermin := 0
	pointermax := min(ulen(text1), ulen(text2))
	pointermid := pointermax
	pointerstart := 0
	for pointermin < pointermid {
		if text1[2*pointerstart:2*pointermid] == text2[2*pointerstart:2*pointermid] {
			pointermin = pointermid
			pointerstart = pointermin
		} else {
			pointermax = pointermid
		}
		pointermid = (pointermax-pointermin)/2 + pointermin
	}
	if isPairStart(text1, pointermid-1) {
		pointermid--
	}
	return pointermid
}

func commonOverlap(text1, text2 string) int {
	text1Length, text2Length := ulen(text1), ulen(text2)
	if text1Length == 0 || text2Length == 0 {
		return 0
	}
	if text1Length > text2Length {
		text1 = tail(text1, text1Length-text2Length)
	} else if text1Length < text2Length {
		text2 = head(text2, text1Length)
	}
	textLength := min(text1Length, text2Length)
	if text1 == text2 {
		return textLength
	}
	best := 0
	length := 1
	for {
		pattern := usub(text1, textLength-length)
		found := find(text2, pattern, 0)
		if found == -1 {
			return best
		}
		length += found
		if found == 0 || usub(text1, textLength-length) == usub(text2, 0, length) {
			best = length
			length++
		}
	}
}

func commonSuffix(text1, text2 string) int {
	len1, len2 := ulen(text1), ulen(text2)
	if text1 == "" || text2 == "" || unitAt(text1, len1-1) != unitAt(text2, len2-1) {
		return 0
	}
	pointermin := 0
	pointermax := min(len1, len2)
	pointermid := pointermax
	pointerend := 0
	for pointermin < pointermid {
		n := 2 * (pointermid - pointerend)
		s1 := 2 * (len1 - pointermid)
		s2 := 2 * (len2 - pointermid)
		if text1[s1:s1+n] == text2[s2:s2+n] {
			pointermin = pointermid
			pointerend = pointermin
		} else {
			pointermax = pointermid
		}
		pointermid = (pointermax-pointermin)/2 + pointermin
	}
	if isPairEnd(text1, len1-pointermid) {
		pointermid--
	}
	return pointermid
}

func halfMatchI(longtext, shorttext string, i int) []string {
	longLength := ulen(longtext)
	seed := usub(longtext, i, i+longLength/4)
	j := -1
	bestCommon := ""
	var bestLongtextA, bestLongtextB, bestShorttextA, bestShorttextB string
	for {
		j = find(shorttext, seed, j+1)
		if j == -1 {
			break
		}
		prefixLength := commonPrefix(tail(longtext, i), tail(shorttext, j))
		suffixLength := commonSuffix(head(longtext, i), head(shorttext, j))
		if ulen(bestCommon) < suffixLength+prefixLength {
			bestCommon = usub(shorttext, j-suffixLength, j) + usub(shorttext, j, j+prefixLength)
			bestLongtextA = usub(longtext, 0, i-suffixLength)
			bestLongtextB = tail(longtext, i+prefixLength)
			bestShorttextA = usub(shorttext, 0, j-suffixLength)
			bestShorttextB = tail(shorttext, j+prefixLength)
		}
	}
	if ulen(bestCommon)*2 >= longLength {
		return []string{bestLongtextA, bestLongtextB, bestShorttextA, bestShorttextB, bestCommon}
	}
	return nil
}

func halfMatch(text1, text2 string) []string {
	len1, len2 := ulen(text1), ulen(text2)
	longtext, shorttext := text2, text1
	if len1 > len2 {
		longtext, shorttext = text1, text2
	}
	longLength := ulen(longtext)
	if longLength < 4 || ulen(shorttext)*2 < longLength {
		return nil
	}
	hm1 := halfMatchI(longtext, shorttext, (longLength+3)/4)
	hm2 := halfMatchI(longtext, shorttext, (longLength+1)/2)
	if hm1 == nil && hm2 == nil {
		return nil
	}
	var hm []string
	switch {
	case hm2 == nil:
		hm = hm1
	case hm1 == nil:
		hm = hm2
	case ulen(hm1[4]) > ulen(hm2[4]):
		hm = hm1
	default:
		hm = hm2
	}
	if len1 > len2 {
		return hm
	}
	return []string{hm[2], hm[3], hm[0], hm[1], hm[4]}
}

func insertAt(diffs []udiff, at int, items ...udiff) []udiff {
	out := make([]udiff, 0, len(diffs)+len(items))
	out = append(out, diffs[:at]...)
	out = append(out, items...)
	return append(out, diffs[at:]...)
}

func removeAt(diffs []udiff, at, n int) []udiff {
	return append(diffs[:at:at], diffs[at+n:]...)
}

func cleanupSemantic(diffs []udiff) []udiff {
	changes := false
	// fast-diff's equalities stack: its length counter can go below zero, and
	// the next pushes then land at negative indexes. A map copies that.
	equalities := map[int]int{}
	equalitiesLength := 0
	lastequality := ""
	hasLast := false
	pointer := 0
	lengthInsertions1, lengthDeletions1 := 0, 0
	lengthInsertions2, lengthDeletions2 := 0, 0
	for pointer < len(diffs) {
		if diffs[pointer].op == DiffEqual {
			equalities[equalitiesLength] = pointer
			equalitiesLength++
			lengthInsertions1 = lengthInsertions2
			lengthDeletions1 = lengthDeletions2
			lengthInsertions2 = 0
			lengthDeletions2 = 0
			lastequality = diffs[pointer].text
			hasLast = true
		} else {
			if diffs[pointer].op == DiffInsert {
				lengthInsertions2 += ulen(diffs[pointer].text)
			} else {
				lengthDeletions2 += ulen(diffs[pointer].text)
			}
			if hasLast && lastequality != "" &&
				ulen(lastequality) <= max(lengthInsertions1, lengthDeletions1) &&
				ulen(lastequality) <= max(lengthInsertions2, lengthDeletions2) {
				top, ok := equalities[equalitiesLength-1]
				if !ok {
					panic(errCleanup)
				}
				diffs = insertAt(diffs, top, udiff{DiffDelete, lastequality})
				diffs[top+1].op = DiffInsert
				equalitiesLength -= 2
				if equalitiesLength > 0 {
					pointer = equalities[equalitiesLength-1]
				} else {
					pointer = -1
				}
				lengthInsertions1, lengthDeletions1 = 0, 0
				lengthInsertions2, lengthDeletions2 = 0, 0
				lastequality, hasLast = "", false
				changes = true
			}
		}
		pointer++
	}

	if changes {
		diffs = cleanupMerge(diffs, false)
	}
	diffs = cleanupSemanticLossless(diffs)

	pointer = 1
	for pointer < len(diffs) {
		if diffs[pointer-1].op == DiffDelete && diffs[pointer].op == DiffInsert {
			deletion := diffs[pointer-1].text
			insertion := diffs[pointer].text
			delLength, insLength := ulen(deletion), ulen(insertion)
			overlapLength1 := commonOverlap(deletion, insertion)
			overlapLength2 := commonOverlap(insertion, deletion)
			if overlapLength1 >= overlapLength2 {
				if 2*overlapLength1 >= delLength || 2*overlapLength1 >= insLength {
					diffs = insertAt(diffs, pointer, udiff{DiffEqual, head(insertion, overlapLength1)})
					diffs[pointer-1].text = head(deletion, delLength-overlapLength1)
					diffs[pointer+1].text = tail(insertion, overlapLength1)
					pointer++
				}
			} else if 2*overlapLength2 >= delLength || 2*overlapLength2 >= insLength {
				diffs = insertAt(diffs, pointer, udiff{DiffEqual, head(deletion, overlapLength2)})
				diffs[pointer-1].op = DiffInsert
				diffs[pointer-1].text = head(insertion, insLength-overlapLength2)
				diffs[pointer+1].op = DiffDelete
				diffs[pointer+1].text = tail(deletion, overlapLength2)
				pointer++
			}
			pointer++
		}
		pointer++
	}
	return diffs
}

func isAlnum(u int) bool {
	return (u >= 0x30 && u <= 0x39) || (u >= 0x41 && u <= 0x5A) || (u >= 0x61 && u <= 0x7A)
}

func isWhitespace(u int) bool {
	switch u {
	case 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x20, 0xA0, 0x1680, 0x2000, 0x2001, 0x2002, 0x2003,
		0x2004, 0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200A, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return false
}

const (
	lf = 0x0A
	cr = 0x0D
)

// blanklineEnd is /\n\r?\n$/.
func blanklineEnd(s string) bool {
	n := ulen(s)
	if n < 2 || unitAt(s, n-1) != lf {
		return false
	}
	return unitAt(s, n-2) == lf || (n >= 3 && unitAt(s, n-2) == cr && unitAt(s, n-3) == lf)
}

// blanklineStart is /^\r?\n\r?\n/.
func blanklineStart(s string) bool {
	i := 0
	if unitAt(s, i) == cr {
		i++
	}
	if unitAt(s, i) != lf {
		return false
	}
	i++
	if unitAt(s, i) == cr {
		i++
	}
	return unitAt(s, i) == lf
}

func semanticScore(one, two string) int {
	if one == "" || two == "" {
		return 6
	}
	char1 := unitAt(one, ulen(one)-1)
	char2 := unitAt(two, 0)
	nonAlnum1 := !isAlnum(char1)
	nonAlnum2 := !isAlnum(char2)
	whitespace1 := nonAlnum1 && isWhitespace(char1)
	whitespace2 := nonAlnum2 && isWhitespace(char2)
	lineBreak1 := whitespace1 && (char1 == cr || char1 == lf)
	lineBreak2 := whitespace2 && (char2 == cr || char2 == lf)
	blankLine1 := lineBreak1 && blanklineEnd(one)
	blankLine2 := lineBreak2 && blanklineStart(two)
	switch {
	case blankLine1 || blankLine2:
		return 5
	case lineBreak1 || lineBreak2:
		return 4
	case nonAlnum1 && !whitespace1 && whitespace2:
		return 3
	case whitespace1 || whitespace2:
		return 2
	case nonAlnum1 || nonAlnum2:
		return 1
	}
	return 0
}

func cleanupSemanticLossless(diffs []udiff) []udiff {
	pointer := 1
	for pointer < len(diffs)-1 {
		if diffs[pointer-1].op == DiffEqual && diffs[pointer+1].op == DiffEqual {
			equality1 := diffs[pointer-1].text
			edit := diffs[pointer].text
			equality2 := diffs[pointer+1].text

			if commonOffset := commonSuffix(equality1, edit); commonOffset > 0 {
				commonString := tail(edit, ulen(edit)-commonOffset)
				equality1 = head(equality1, ulen(equality1)-commonOffset)
				edit = commonString + head(edit, ulen(edit)-commonOffset)
				equality2 = commonString + equality2
			}

			bestEquality1, bestEdit, bestEquality2 := equality1, edit, equality2
			bestScore := semanticScore(equality1, edit) + semanticScore(edit, equality2)
			for head(edit, 1) == head(equality2, 1) {
				equality1 += head(edit, 1)
				edit = tail(edit, 1) + head(equality2, 1)
				equality2 = tail(equality2, 1)
				score := semanticScore(equality1, edit) + semanticScore(edit, equality2)
				if score >= bestScore {
					bestScore = score
					bestEquality1, bestEdit, bestEquality2 = equality1, edit, equality2
				}
			}

			if diffs[pointer-1].text != bestEquality1 {
				if bestEquality1 == "" {
					diffs = removeAt(diffs, pointer-1, 1)
					pointer--
				} else {
					diffs[pointer-1].text = bestEquality1
				}
				diffs[pointer].text = bestEdit
				if bestEquality2 == "" {
					diffs = removeAt(diffs, pointer+1, 1)
					pointer--
				} else {
					diffs[pointer+1].text = bestEquality2
				}
			}
		}
		pointer++
	}
	return diffs
}

func cleanupMerge(diffs []udiff, fixUnicode bool) []udiff {
	diffs = append(diffs, udiff{DiffEqual, ""})
	pointer := 0
	countDelete, countInsert := 0, 0
	textDelete, textInsert := "", ""
	for pointer < len(diffs) {
		if pointer < len(diffs)-1 && diffs[pointer].text == "" {
			diffs = removeAt(diffs, pointer, 1)
			continue
		}
		switch diffs[pointer].op {
		case DiffInsert:
			countInsert++
			textInsert += diffs[pointer].text
			pointer++
		case DiffDelete:
			countDelete++
			textDelete += diffs[pointer].text
			pointer++
		case DiffEqual:
			previousEquality := pointer - countInsert - countDelete - 1
			if fixUnicode {
				if previousEquality >= 0 && isPairStart(diffs[previousEquality].text, ulen(diffs[previousEquality].text)-1) {
					prevText := diffs[previousEquality].text
					stray := tail(prevText, ulen(prevText)-1)
					diffs[previousEquality].text = head(prevText, ulen(prevText)-1)
					textDelete = stray + textDelete
					textInsert = stray + textInsert
					if diffs[previousEquality].text == "" {
						diffs = removeAt(diffs, previousEquality, 1)
						pointer--
						k := previousEquality - 1
						if k >= 0 && diffs[k].op == DiffInsert {
							countInsert++
							textInsert = diffs[k].text + textInsert
							k--
						}
						if k >= 0 && diffs[k].op == DiffDelete {
							countDelete++
							textDelete = diffs[k].text + textDelete
							k--
						}
						previousEquality = k
					}
				}
				if isPairEnd(diffs[pointer].text, 0) {
					stray := head(diffs[pointer].text, 1)
					diffs[pointer].text = tail(diffs[pointer].text, 1)
					textDelete += stray
					textInsert += stray
				}
			}
			if pointer < len(diffs)-1 && diffs[pointer].text == "" {
				diffs = removeAt(diffs, pointer, 1)
				break
			}
			if textDelete != "" || textInsert != "" {
				if textDelete != "" && textInsert != "" {
					if commonlength := commonPrefix(textInsert, textDelete); commonlength != 0 {
						if previousEquality >= 0 {
							diffs[previousEquality].text += head(textInsert, commonlength)
						} else {
							diffs = insertAt(diffs, 0, udiff{DiffEqual, head(textInsert, commonlength)})
							pointer++
						}
						textInsert = tail(textInsert, commonlength)
						textDelete = tail(textDelete, commonlength)
					}
					if commonlength := commonSuffix(textInsert, textDelete); commonlength != 0 {
						diffs[pointer].text = tail(textInsert, ulen(textInsert)-commonlength) + diffs[pointer].text
						textInsert = head(textInsert, ulen(textInsert)-commonlength)
						textDelete = head(textDelete, ulen(textDelete)-commonlength)
					}
				}
				n := countInsert + countDelete
				switch {
				case textDelete == "" && textInsert == "":
					diffs = removeAt(diffs, pointer-n, n)
					pointer -= n
				case textDelete == "":
					diffs = insertAt(removeAt(diffs, pointer-n, n), pointer-n, udiff{DiffInsert, textInsert})
					pointer = pointer - n + 1
				case textInsert == "":
					diffs = insertAt(removeAt(diffs, pointer-n, n), pointer-n, udiff{DiffDelete, textDelete})
					pointer = pointer - n + 1
				default:
					diffs = insertAt(removeAt(diffs, pointer-n, n), pointer-n,
						udiff{DiffDelete, textDelete}, udiff{DiffInsert, textInsert})
					pointer = pointer - n + 2
				}
			}
			if pointer != 0 && diffs[pointer-1].op == DiffEqual {
				diffs[pointer-1].text += diffs[pointer].text
				diffs = removeAt(diffs, pointer, 1)
			} else {
				pointer++
			}
			countInsert, countDelete = 0, 0
			textDelete, textInsert = "", ""
		}
	}
	if diffs[len(diffs)-1].text == "" {
		diffs = diffs[:len(diffs)-1]
	}

	changes := false
	pointer = 1
	for pointer < len(diffs)-1 {
		if diffs[pointer-1].op == DiffEqual && diffs[pointer+1].op == DiffEqual {
			prev := diffs[pointer-1].text
			cur := diffs[pointer].text
			nxt := diffs[pointer+1].text
			curLength := ulen(cur)
			if usub(cur, curLength-ulen(prev)) == prev {
				diffs[pointer].text = prev + usub(cur, 0, curLength-ulen(prev))
				diffs[pointer+1].text = prev + nxt
				diffs = removeAt(diffs, pointer-1, 1)
				changes = true
			} else if head(cur, ulen(nxt)) == nxt {
				diffs[pointer-1].text += nxt
				diffs[pointer].text = tail(cur, ulen(nxt)) + nxt
				diffs = removeAt(diffs, pointer+1, 1)
				changes = true
			}
		}
		pointer++
	}
	if changes {
		diffs = cleanupMerge(diffs, fixUnicode)
	}
	return diffs
}

func makeEditSplice(before, oldMiddle, newMiddle, after string) []udiff {
	if isPairStart(before, ulen(before)-1) || isPairEnd(after, 0) {
		return nil
	}
	out := []udiff{}
	for _, d := range []udiff{{DiffEqual, before}, {DiffDelete, oldMiddle}, {DiffInsert, newMiddle}, {DiffEqual, after}} {
		if d.text != "" {
			out = append(out, d)
		}
	}
	return out
}

func findCursorEditDiff(oldText, newText string, cursor *Cursor) []udiff {
	oldRange := cursor.OldRange
	newRange := cursor.NewRange
	oldLength, newLength := ulen(oldText), ulen(newText)
	if oldRange.Length == 0 && (newRange == nil || newRange.Length == 0) {
		oldCursor := oldRange.Index
		oldBefore := uslice(oldText, 0, oldCursor)
		oldAfter := uslice(oldText, oldCursor)
		hasNew := newRange != nil
		maybeNewCursor := 0
		if hasNew {
			maybeNewCursor = newRange.Index
		}

		// Is this an insert or delete right before oldCursor?
		newCursor := oldCursor + newLength - oldLength
		if (!hasNew || maybeNewCursor == newCursor) && newCursor >= 0 && newCursor <= newLength {
			newBefore := head(newText, newCursor)
			newAfter := tail(newText, newCursor)
			if newAfter == oldAfter {
				prefixLength := min(oldCursor, newCursor)
				oldPrefix := uslice(oldBefore, 0, prefixLength)
				newPrefix := uslice(newBefore, 0, prefixLength)
				if oldPrefix == newPrefix {
					oldMiddle := uslice(oldBefore, prefixLength)
					newMiddle := uslice(newBefore, prefixLength)
					return makeEditSplice(oldPrefix, oldMiddle, newMiddle, oldAfter)
				}
			}
		}

		// Is this an insert or delete right after oldCursor?
		if !hasNew || maybeNewCursor == oldCursor {
			c := oldCursor
			newBefore := uslice(newText, 0, c)
			newAfter := uslice(newText, c)
			if newBefore == oldBefore {
				suffixLength := min(oldLength-c, newLength-c)
				oldSuffix := uslice(oldAfter, ulen(oldAfter)-suffixLength)
				newSuffix := uslice(newAfter, ulen(newAfter)-suffixLength)
				if oldSuffix == newSuffix {
					oldMiddle := uslice(oldAfter, 0, ulen(oldAfter)-suffixLength)
					newMiddle := uslice(newAfter, 0, ulen(newAfter)-suffixLength)
					return makeEditSplice(oldBefore, oldMiddle, newMiddle, oldSuffix)
				}
			}
		}
	}

	if oldRange.Length > 0 && newRange != nil && newRange.Length == 0 {
		oldPrefix := uslice(oldText, 0, oldRange.Index)
		oldSuffix := uslice(oldText, oldRange.Index+oldRange.Length)
		prefixLength, suffixLength := ulen(oldPrefix), ulen(oldSuffix)
		if newLength >= prefixLength+suffixLength {
			newPrefix := head(newText, prefixLength)
			newSuffix := uslice(newText, newLength-suffixLength)
			if oldPrefix == newPrefix && oldSuffix == newSuffix {
				oldMiddle := uslice(oldText, prefixLength, oldLength-suffixLength)
				newMiddle := uslice(newText, prefixLength, newLength-suffixLength)
				return makeEditSplice(oldPrefix, oldMiddle, newMiddle, oldSuffix)
			}
		}
	}
	return nil
}
