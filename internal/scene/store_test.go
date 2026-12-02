package scene

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStorePersistsMutationsAndRejectsStaleRevision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "drawing.excalidraw")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	events, unsubscribe := store.Subscribe()
	defer unsubscribe()

	initial := uint64(0)
	added, err := store.Add([]Element{{
		"type": "rectangle", "x": 10.0, "y": 20.0, "width": 80.0, "height": 40.0,
	}}, &initial, "test")
	if err != nil {
		t.Fatalf("Add() = %v", err)
	}
	if added.Revision != 1 || len(added.Scene.Elements) != 1 {
		t.Fatalf("Add() snapshot = %#v", added)
	}
	id, _ := added.Scene.Elements[0]["id"].(string)
	if id == "" {
		t.Fatal("normalized element has no ID")
	}
	if event := <-events; event.Source != "test" || event.Revision != 1 {
		t.Fatalf("event = %#v", event)
	}

	_, err = store.Update([]Patch{{ID: id, Changes: map[string]any{"backgroundColor": "#ffc9c9"}}}, &initial, "test")
	if !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale Update() error = %v, want ErrRevisionConflict", err)
	}
	current := uint64(1)
	updated, err := store.Update([]Patch{{ID: id, Changes: map[string]any{"backgroundColor": "#ffc9c9"}}}, &current, "test")
	if err != nil {
		t.Fatalf("Update() = %v", err)
	}
	if got := updated.Scene.Elements[0]["backgroundColor"]; got != "#ffc9c9" {
		t.Fatalf("backgroundColor = %v", got)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("persistent scene: %v", err)
	}
	reloaded, err := NewStore(path)
	if err != nil {
		t.Fatalf("NewStore(persisted) = %v", err)
	}
	loaded := reloaded.Snapshot()
	if len(loaded.Scene.Elements) != 1 || loaded.Scene.Elements[0]["id"] != id {
		t.Fatalf("reloaded scene = %#v", loaded.Scene)
	}
}

func TestDeleteIsAtomicWhenAnIDIsMissing(t *testing.T) {
	store, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	added, err := store.Add([]Element{{"id": "kept", "type": "ellipse"}}, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Delete([]string{"kept", "missing"}, &added.Revision, "test")
	if err == nil {
		t.Fatal("Delete() succeeded with a missing ID")
	}
	if got := len(store.Snapshot().Scene.Elements); got != 1 {
		t.Fatalf("element count after failed delete = %d, want 1", got)
	}
}

func TestBoundLabelsArrowBindingsAndCascadeDelete(t *testing.T) {
	store, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}

	added, err := store.Add([]Element{
		{
			"id": "box-a", "type": "rectangle", "x": 80.0, "y": 140.0, "width": 220.0, "height": 100.0,
			"label": map[string]any{"text": "Box A", "fontSize": 18.0},
		},
		{
			"id": "box-b", "type": "rectangle", "x": 460.0, "y": 140.0, "width": 220.0, "height": 100.0,
			"label": map[string]any{"text": "Box B", "fontSize": 18.0},
		},
		{
			"id": "link", "type": "arrow", "x": 300.0, "y": 190.0,
			"points": []any{[]any{0.0, 0.0}, []any{160.0, 0.0}},
			"start":  map[string]any{"id": "box-a", "fixedPoint": []any{1.0, 0.5}},
			"end":    map[string]any{"id": "box-b", "fixedPoint": []any{0.0, 0.5}},
			"label":  map[string]any{"text": "POST /mcp", "fontSize": 14.0},
		},
	}, nil, "test")
	if err != nil {
		t.Fatalf("Add() = %v", err)
	}
	// 2 rectangles + 1 arrow + 3 bound text labels = 6 canonical elements.
	if got := len(added.Scene.Elements); got != 6 {
		t.Fatalf("element count = %d, want 6", got)
	}

	byID := map[string]Element{}
	for _, el := range added.Scene.Elements {
		byID[stringField(el, "id")] = el
	}
	if _, leaked := byID["box-a"]["label"]; leaked {
		t.Fatal("shorthand label field should be stripped from persisted container element")
	}
	if got := stringField(byID["box-a-label"], "containerId"); got != "box-a" {
		t.Fatalf("box-a-label containerId = %q, want box-a", got)
	}
	if got := stringField(byID["link-label"], "containerId"); got != "link" {
		t.Fatalf("link-label containerId = %q, want link", got)
	}
	if bound, _ := byID["box-a"]["boundElements"].([]any); len(bound) != 2 {
		t.Fatalf("box-a boundElements = %#v, want text + arrow (2)", bound)
	}
	if startBinding, _ := byID["link"]["startBinding"].(map[string]any); stringField(startBinding, "elementId") != "box-a" {
		t.Fatalf("link startBinding = %#v, want elementId box-a", startBinding)
	}

	// Patching label updates bound text and widens estimated width for longer copy.
	initialWidth := number(byID["box-a-label"]["width"], 0)
	updated, err := store.Update([]Patch{
		{ID: "box-a", Changes: map[string]any{"label": map[string]any{"text": "Much Longer Container Label Text"}}},
	}, &added.Revision, "test")
	if err != nil {
		t.Fatalf("Update(label) = %v", err)
	}
	var updatedLabel Element
	for _, el := range updated.Scene.Elements {
		if stringField(el, "id") == "box-a-label" {
			updatedLabel = el
		}
	}
	if got := stringField(updatedLabel, "text"); got != "Much Longer Container Label Text" {
		t.Fatalf("updated label text = %q", got)
	}
	if got := number(updatedLabel["width"], 0); got <= initialWidth {
		t.Fatalf("updated label width = %v, want > %v", got, initialWidth)
	}

	// Deleting box-a cascade-deletes box-a-label and clears link.startBinding.
	afterDelete, err := store.Delete([]string{"box-a"}, &updated.Revision, "test")
	if err != nil {
		t.Fatalf("Delete(box-a) = %v", err)
	}
	if got := len(afterDelete.Scene.Elements); got != 4 {
		t.Fatalf("element count after cascade delete = %d, want 4", got)
	}
	for _, el := range afterDelete.Scene.Elements {
		id := stringField(el, "id")
		if id == "box-a" || id == "box-a-label" {
			t.Fatalf("element %q should have been cascade-deleted", id)
		}
		if id == "link" && el["startBinding"] != nil {
			t.Fatalf("link startBinding should be cleared after box-a deletion, got %#v", el["startBinding"])
		}
	}
}

func TestUpdateTextRefreshesDimensionsAndOriginalText(t *testing.T) {
	store, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	added, err := store.Add([]Element{
		{"id": "title", "type": "text", "text": "Short", "fontSize": 24.0},
	}, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	shortWidth := number(added.Scene.Elements[0]["width"], 0)

	longText := "Live Excalidraw via MCP — auto-fit keeps everything in view"
	updated, err := store.Update([]Patch{
		{ID: "title", Changes: map[string]any{"text": longText}},
	}, &added.Revision, "test")
	if err != nil {
		t.Fatal(err)
	}
	el := updated.Scene.Elements[0]
	if got := stringField(el, "originalText"); got != longText {
		t.Fatalf("originalText = %q, want %q", got, longText)
	}
	if got := number(el["width"], 0); got <= shortWidth*3 {
		t.Fatalf("updated width = %v, expected much wider than %v", got, shortWidth)
	}
}
