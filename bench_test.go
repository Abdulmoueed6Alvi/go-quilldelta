package quilldelta

import (
	"strings"
	"testing"
)

func benchDoc() *Delta {
	d := &Delta{}
	for i := 0; i < 50; i++ {
		d.Insert("Lorem ipsum dolor sit amet, consectetur adipiscing elit. ", nil)
		d.Insert("bold words", Attrs("bold", true))
		d.Insert("\n", Attrs("header", 2))
	}
	return d
}

func BenchmarkCompose(b *testing.B) {
	doc := benchDoc()
	change := new(Delta).Retain(1000, nil).Insert("typed", nil).Retain(500, Attrs("italic", true)).Delete(20)
	for i := 0; i < b.N; i++ {
		if _, err := doc.Compose(change); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTransform(b *testing.B) {
	a := new(Delta).Retain(100, nil).Insert("hello", nil).Delete(3)
	c := new(Delta).Retain(50, nil).Retain(80, Attrs("bold", true)).Insert("x", nil)
	for i := 0; i < b.N; i++ {
		if _, err := a.Transform(c, true); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDiff(b *testing.B) {
	doc := benchDoc()
	text := strings.Replace(doc.String(), "dolor", "color", 3)
	other, _ := FromJSON([]byte(text))
	other.Insert("more", nil)
	for i := 0; i < b.N; i++ {
		if _, err := doc.Diff(other); err != nil {
			b.Fatal(err)
		}
	}
}
