package quilldelta_test

import (
	"encoding/json"
	"fmt"

	quilldelta "github.com/Abdulmoueed6Alvi/go-quilldelta"
)

func Example() {
	doc := new(quilldelta.Delta).
		Insert("Gandalf", quilldelta.Attrs("bold", true)).
		Insert(" the ", nil).
		Insert("Grey", quilldelta.Attrs("color", "#ccc"))
	change := new(quilldelta.Delta).Retain(12, nil).Delete(4).Insert("White", quilldelta.Attrs("color", "#fff"))

	doc, err := doc.Compose(change)
	if err != nil {
		panic(err)
	}
	fmt.Println(doc)
	// Output:
	// {"ops":[{"insert":"Gandalf","attributes":{"bold":true}},{"insert":" the "},{"insert":"White","attributes":{"color":"#fff"}}]}
}

// A change that Quill sent, read with encoding/json and applied to the
// stored document.
func ExampleDelta_Compose() {
	stored, _ := quilldelta.FromJSON([]byte(`{"ops":[{"insert":"Hello world\n"}]}`))

	var change quilldelta.Delta
	if err := json.Unmarshal([]byte(`{"ops":[{"retain":6},{"retain":5,"attributes":{"bold":true}}]}`), &change); err != nil {
		panic(err)
	}
	doc, err := stored.Compose(&change)
	if err != nil {
		panic(err)
	}
	out, _ := json.Marshal(doc)
	fmt.Println(string(out))
	// Output:
	// {"ops":[{"insert":"Hello "},{"insert":"world","attributes":{"bold":true}},{"insert":"\n"}]}
}

// Two people typed at the same time, both against version 1 of the document.
// Transform turns Bob's change into one that applies after Alice's.
func ExampleDelta_Transform() {
	alice := new(quilldelta.Delta).Insert("Hi ", nil)
	bob := new(quilldelta.Delta).Retain(5, nil).Insert("!", nil)

	bobAfterAlice, _ := alice.Transform(bob, true)
	fmt.Println(bobAfterAlice)

	// Moving a cursor works the same way.
	fmt.Println(alice.TransformPosition(5, false))
	// Output:
	// {"ops":[{"retain":8},{"insert":"!"}]}
	// 8
}

func ExampleDelta_Diff() {
	before := new(quilldelta.Delta).Insert("Hello world\n", nil)
	after := new(quilldelta.Delta).Insert("Hello ", nil).Insert("brave", quilldelta.Attrs("italic", true)).Insert(" world\n", nil)

	change, _ := before.Diff(after)
	fmt.Println(change)
	// Output:
	// {"ops":[{"retain":6},{"insert":"brave","attributes":{"italic":true}},{"insert":" "}]}
}

// Invert gives the change that undoes another, for an undo stack.
func ExampleDelta_Invert() {
	doc := new(quilldelta.Delta).Insert("Hello world", quilldelta.Attrs("bold", true))
	change := new(quilldelta.Delta).Retain(6, nil).Delete(5).Insert("Go", nil)

	undo, _ := change.Invert(doc)
	fmt.Println(undo)

	changed, _ := doc.Compose(change)
	back, _ := changed.Compose(undo)
	fmt.Println(back.Equal(doc))
	// Output:
	// {"ops":[{"retain":6},{"insert":"world","attributes":{"bold":true}},{"delete":2}]}
	// true
}

func ExampleDelta_EachLine() {
	doc := new(quilldelta.Delta).
		Insert("Shopping", nil).Insert("\n", quilldelta.Attrs("header", 1)).
		Insert("milk", nil).Insert("\n", quilldelta.Attrs("list", "bullet")).
		Insert("bread", nil).Insert("\n", quilldelta.Attrs("list", "bullet"))

	doc.EachLine(func(line *quilldelta.Delta, attributes quilldelta.AttributeMap, i int) bool {
		text, _ := line.Ops[0].Text()
		fmt.Println(i, text, attributes)
		return true
	}, "")
	// Output:
	// 0 Shopping map[header:1]
	// 1 milk map[list:bullet]
	// 2 bread map[list:bullet]
}

// Lengths count UTF-16 code units, as in the browser.
func ExampleDelta_Length() {
	doc := new(quilldelta.Delta).Insert("I ❤ 😀", nil).InsertEmbed(map[string]any{"image": "cat.png"}, nil)
	fmt.Println(doc.Length())
	// Output:
	// 7
}
