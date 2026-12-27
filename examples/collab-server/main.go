// A small collaborative editing server for Quill, in the style of the
// operational transformation servers behind many shared editors.
//
// Each client sends the change Quill gave it, with the version of the
// document it was typed against. Changes made meanwhile by other people are
// transformed out of the way, and the server keeps the document and the list
// of changes.
//
// Run it with no arguments to see two people typing at once; run it with
// -listen :8080 to serve POST /changes for real clients.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"sync"

	quilldelta "github.com/Abdulmoueed6Alvi/go-quilldelta"
)

type document struct {
	mu      sync.Mutex
	doc     *quilldelta.Delta
	history []*quilldelta.Delta // history[i] turns version i into version i+1
}

// apply takes a change made against version, and returns the change as it was
// applied (after the changes made since) and the new version.
func (d *document) apply(version int, change *quilldelta.Delta) (*quilldelta.Delta, int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if version < 0 || version > len(d.history) {
		return nil, 0, fmt.Errorf("unknown version %d", version)
	}
	for _, later := range d.history[version:] {
		// The server's changes came first, so they win ties.
		var err error
		if change, err = later.Transform(change, true); err != nil {
			return nil, 0, err
		}
	}
	doc, err := d.doc.Compose(change)
	if err != nil {
		return nil, 0, err
	}
	d.doc = doc
	d.history = append(d.history, change)
	return change, len(d.history), nil
}

func (d *document) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST a change", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Version int              `json:"version"`
		Delta   quilldelta.Delta `json:"delta"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	applied, version, err := d.apply(req.Version, &req.Delta)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"version": version, "delta": applied})
}

func main() {
	listen := flag.String("listen", "", "address to serve on, such as :8080")
	flag.Parse()

	d := &document{doc: new(quilldelta.Delta).Insert("Hello world\n", nil)}
	if *listen != "" {
		http.HandleFunc("/changes", d.handle)
		log.Printf("serving on %s", *listen)
		log.Fatal(http.ListenAndServe(*listen, nil))
	}

	// Alice and Bob both start from version 0: "Hello world\n".
	alice := new(quilldelta.Delta).Retain(6, nil).Insert("brave ", quilldelta.Attrs("italic", true))
	bob := new(quilldelta.Delta).Retain(11, nil).Insert("!", nil)

	if _, _, err := d.apply(0, alice); err != nil {
		log.Fatal(err)
	}
	afterAlice := d.doc
	bobApplied, version, err := d.apply(0, bob)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Bob's change as applied:", bobApplied)
	fmt.Println("version", version, d.doc)

	// Undo Bob's change: invert it against the document it was applied to.
	undo, err := bobApplied.Invert(afterAlice)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("undo:", undo)
}
