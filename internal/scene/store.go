package scene

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var ErrRevisionConflict = errors.New("scene revision conflict")

type Store struct {
	mu          sync.RWMutex
	path        string
	revision    uint64
	scene       Scene
	nextSubID   uint64
	subscribers map[uint64]chan Event
}

func NewStore(path string) (*Store, error) {
	initial, err := normalizeScene(Scene{})
	if err != nil {
		return nil, err
	}
	s := &Store{path: path, scene: initial, subscribers: map[uint64]chan Event{}}
	if path == "" {
		return s, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read scene: %w", err)
	}
	var loaded Scene
	if err := json.Unmarshal(data, &loaded); err != nil {
		return nil, fmt.Errorf("decode scene: %w", err)
	}
	loaded, err = normalizeScene(loaded)
	if err != nil {
		return nil, fmt.Errorf("normalize scene: %w", err)
	}
	s.scene = loaded
	return s, nil
}

func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Snapshot{Revision: s.revision, Scene: cloneScene(s.scene)}
}

func (s *Store) Replace(next Scene, expected *uint64, source string) (Snapshot, error) {
	return s.mutate(expected, source, func(_ Scene) (Scene, error) {
		return normalizeScene(next)
	})
}

func (s *Store) Add(elements []Element, expected *uint64, source string) (Snapshot, error) {
	return s.mutate(expected, source, func(next Scene) (Scene, error) {
		existing := make(map[string]struct{}, len(next.Elements))
		for _, element := range next.Elements {
			if id, ok := element["id"].(string); ok {
				existing[id] = struct{}{}
			}
		}
		for i, element := range elements {
			items, err := expandElement(element)
			if err != nil {
				return Scene{}, fmt.Errorf("element %d: %w", i, err)
			}
			for _, item := range items {
				id := item["id"].(string)
				if _, exists := existing[id]; exists {
					return Scene{}, fmt.Errorf("element %d: duplicate id %q", i, id)
				}
				existing[id] = struct{}{}
				next.Elements = append(next.Elements, item)
			}
		}
		syncSceneBindings(next.Elements)
		return next, nil
	})
}

func (s *Store) Update(patches []Patch, expected *uint64, source string) (Snapshot, error) {
	return s.mutate(expected, source, func(next Scene) (Scene, error) {
		for i, patch := range patches {
			index := findElementIndex(next.Elements, patch.ID)
			if index < 0 {
				return Scene{}, fmt.Errorf("patch %d: element %q not found", i, patch.ID)
			}
			updated := cloneMap(next.Elements[index])
			rawLabel, hasLabel := patch.Changes["label"]
			for key, value := range patch.Changes {
				if key != "id" && key != "label" {
					updated[key] = cloneValue(value)
				}
			}
			if stringField(updated, "type") == "text" {
				refreshPatchedTextFields(updated, patch.Changes)
			}
			normalizeArrowShorthandBindings(updated)
			updated["version"] = number(updated["version"], 1) + 1
			updated["versionNonce"] = float64(randomPositiveInt())
			normalized, err := normalizeElement(updated)
			if err != nil {
				return Scene{}, fmt.Errorf("patch %d: %w", i, err)
			}
			next.Elements[index] = normalized
			if hasLabel {
				if err := applyLabelPatch(&next, index, rawLabel); err != nil {
					return Scene{}, fmt.Errorf("patch %d: %w", i, err)
				}
			}
		}
		syncSceneBindings(next.Elements)
		return next, nil
	})
}

func (s *Store) Delete(ids []string, expected *uint64, source string) (Snapshot, error) {
	return s.mutate(expected, source, func(next Scene) (Scene, error) {
		remove := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			remove[id] = struct{}{}
		}
		foundRequested := 0
		for _, element := range next.Elements {
			id, _ := element["id"].(string)
			if _, requested := remove[id]; requested {
				foundRequested++
			}
		}
		if foundRequested != len(remove) {
			return Scene{}, fmt.Errorf("one or more element IDs were not found")
		}
		// Cascade-delete bound text elements owned by deleted shapes or arrows.
		for _, element := range next.Elements {
			if containerID := stringField(element, "containerId"); containerID != "" {
				if _, deletedParent := remove[containerID]; deletedParent {
					if id := stringField(element, "id"); id != "" {
						remove[id] = struct{}{}
					}
				}
			}
		}
		kept := make([]Element, 0, len(next.Elements))
		for _, element := range next.Elements {
			id, _ := element["id"].(string)
			if _, deleted := remove[id]; deleted {
				continue
			}
			pruneDeletedBindings(element, remove)
			kept = append(kept, element)
		}
		next.Elements = kept
		return next, nil
	})
}

func findElementIndex(elements []Element, id string) int {
	for i, element := range elements {
		if stringField(element, "id") == id {
			return i
		}
	}
	return -1
}

func refreshPatchedTextFields(updated Element, changes map[string]any) {
	_, changedText := changes["text"]
	_, changedSize := changes["fontSize"]
	_, changedLineHeight := changes["lineHeight"]
	if !changedText && !changedSize && !changedLineHeight {
		return
	}
	if changedText {
		if _, explicitOriginal := changes["originalText"]; !explicitOriginal {
			updated["originalText"] = stringField(updated, "text")
		}
	}
	if _, explicitWidth := changes["width"]; !explicitWidth {
		delete(updated, "width")
	}
	if _, explicitHeight := changes["height"]; !explicitHeight {
		delete(updated, "height")
	}
}

func applyLabelPatch(next *Scene, parentIndex int, rawLabel any) error {
	parent := next.Elements[parentIndex]
	parentID := stringField(parent, "id")
	parentType := stringField(parent, "type")
	if !supportsLabel(parentType) {
		return fmt.Errorf("type %q does not support label", parentType)
	}
	existingIndex := findBoundTextIndex(next.Elements, parentID)
	if rawLabel == nil {
		if existingIndex >= 0 {
			labelID := stringField(next.Elements[existingIndex], "id")
			next.Elements = append(next.Elements[:existingIndex], next.Elements[existingIndex+1:]...)
			removeBoundElement(parent, labelID)
		}
		return nil
	}
	spec, ok, err := parseLabelSpec(rawLabel)
	if err != nil {
		return err
	}
	if !ok {
		if existingIndex >= 0 {
			labelID := stringField(next.Elements[existingIndex], "id")
			next.Elements = append(next.Elements[:existingIndex], next.Elements[existingIndex+1:]...)
			removeBoundElement(parent, labelID)
		}
		return nil
	}
	if existingIndex >= 0 {
		labelElement := cloneMap(next.Elements[existingIndex])
		labelElement["text"] = spec.text
		labelElement["originalText"] = spec.text
		if spec.hasFontSize {
			labelElement["fontSize"] = spec.fontSize
		}
		if spec.hasFontFamily {
			labelElement["fontFamily"] = spec.fontFamily
		}
		if spec.strokeColor != "" {
			labelElement["strokeColor"] = spec.strokeColor
		}
		if spec.textAlign != "" {
			labelElement["textAlign"] = spec.textAlign
		}
		if spec.verticalAlign != "" {
			labelElement["verticalAlign"] = spec.verticalAlign
		}
		delete(labelElement, "width")
		delete(labelElement, "height")
		labelElement["version"] = number(labelElement["version"], 1) + 1
		labelElement["versionNonce"] = float64(randomPositiveInt())
		normalizedLabel, err := normalizeElement(labelElement)
		if err != nil {
			return err
		}
		next.Elements[existingIndex] = normalizedLabel
		return nil
	}
	labelElement, err := buildBoundTextElement(parent, spec)
	if err != nil {
		return err
	}
	labelID := stringField(labelElement, "id")
	if findElementIndex(next.Elements, labelID) >= 0 {
		return fmt.Errorf("duplicate id %q", labelID)
	}
	appendBoundElement(parent, labelID, "text")
	next.Elements = append(next.Elements, labelElement)
	return nil
}

func pruneDeletedBindings(element Element, removed map[string]struct{}) {
	if bound, ok := element["boundElements"].([]any); ok && len(bound) > 0 {
		kept := make([]any, 0, len(bound))
		for _, item := range bound {
			if m, ok := item.(map[string]any); ok {
				if _, deleted := removed[stringField(m, "id")]; deleted {
					continue
				}
			}
			kept = append(kept, item)
		}
		if len(kept) == 0 {
			element["boundElements"] = nil
		} else {
			element["boundElements"] = kept
		}
	}
	for _, key := range []string{"startBinding", "endBinding"} {
		if binding, ok := element[key].(map[string]any); ok {
			if _, deleted := removed[stringField(binding, "elementId")]; deleted {
				element[key] = nil
			}
		}
	}
}

func (s *Store) Clear(expected *uint64, source string) (Snapshot, error) {
	return s.mutate(expected, source, func(next Scene) (Scene, error) {
		next.Elements = []Element{}
		next.Files = map[string]any{}
		return next, nil
	})
}

func (s *Store) Subscribe() (<-chan Event, func()) {
	s.mu.Lock()
	id := s.nextSubID
	s.nextSubID++
	ch := make(chan Event, 8)
	s.subscribers[id] = ch
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subscribers, id)
		s.mu.Unlock()
	}
}

func (s *Store) mutate(expected *uint64, source string, change func(Scene) (Scene, error)) (Snapshot, error) {
	s.mu.Lock()
	if expected != nil && *expected != s.revision {
		actual := s.revision
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("%w: expected %d, current %d", ErrRevisionConflict, *expected, actual)
	}
	next, err := change(cloneScene(s.scene))
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	next, err = normalizeScene(next)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if err := persist(s.path, next); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	s.revision++
	s.scene = next
	snapshot := Snapshot{Revision: s.revision, Scene: cloneScene(next)}
	subscribers := make([]chan Event, 0, len(s.subscribers))
	for _, ch := range s.subscribers {
		subscribers = append(subscribers, ch)
	}
	s.mu.Unlock()

	event := Event{Snapshot: snapshot, Source: source}
	for _, ch := range subscribers {
		select {
		case ch <- event:
		default:
		}
	}
	return snapshot, nil
}

func persist(path string, scene Scene) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create scene directory: %w", err)
	}
	data, err := json.MarshalIndent(scene, "", "  ")
	if err != nil {
		return fmt.Errorf("encode scene: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".scene-*")
	if err != nil {
		return fmt.Errorf("create temporary scene: %w", err)
	}
	name := temp.Name()
	defer os.Remove(name)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write scene: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync scene: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close scene: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("replace scene: %w", err)
	}
	return nil
}

func cloneScene(in Scene) Scene {
	out := in
	out.Elements = make([]Element, len(in.Elements))
	for i, element := range in.Elements {
		out.Elements[i] = cloneMap(element)
	}
	out.AppState = cloneMap(in.AppState)
	out.Files = cloneMap(in.Files)
	return out
}

func cloneMap[M ~map[string]any](in M) M {
	if in == nil {
		return nil
	}
	out := make(M, len(in))
	for key, value := range in {
		out[key] = cloneValue(value)
	}
	return out
}

func cloneValue(value any) any {
	switch value := value.(type) {
	case map[string]any:
		return cloneMap(value)
	case Element:
		return cloneMap(value)
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = cloneValue(item)
		}
		return out
	case []Element:
		out := make([]Element, len(value))
		for i, item := range value {
			out[i] = cloneMap(item)
		}
		return out
	default:
		return value
	}
}
