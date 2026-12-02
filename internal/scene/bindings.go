package scene

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

var labelContainerTypes = map[string]bool{
	"rectangle": true,
	"diamond":   true,
	"ellipse":   true,
	"arrow":     true,
	"line":      true,
}

func supportsLabel(typeName string) bool {
	return labelContainerTypes[typeName]
}

func estimateTextDimensions(text string, fontSize float64, lineHeight float64) (float64, float64) {
	lines := strings.Split(text, "\n")
	maxRunes := 1
	for _, line := range lines {
		maxRunes = max(maxRunes, utf8.RuneCountInString(line))
	}
	// Use a 0.65 width factor so Excalifont glyphs do not clip before browser measurement.
	width := math.Max(20, float64(maxRunes)*fontSize*0.65)
	height := math.Max(fontSize*lineHeight, float64(len(lines))*fontSize*lineHeight)
	return width, height
}

func expandElement(in Element) ([]Element, error) {
	if in == nil {
		return nil, fmt.Errorf("element must be an object")
	}
	parent := cloneMap(in)
	rawLabel, hasLabel := parent["label"]
	delete(parent, "label")

	normalizeArrowShorthandBindings(parent)

	normalizedParent, err := normalizeElement(parent)
	if err != nil {
		return nil, err
	}

	if !hasLabel || rawLabel == nil {
		return []Element{normalizedParent}, nil
	}

	typeName, _ := normalizedParent["type"].(string)
	if !supportsLabel(typeName) {
		return nil, fmt.Errorf("type %q does not support label", typeName)
	}

	spec, ok, err := parseLabelSpec(rawLabel)
	if err != nil {
		return nil, err
	}
	if !ok {
		return []Element{normalizedParent}, nil
	}

	labelElement, err := buildBoundTextElement(normalizedParent, spec)
	if err != nil {
		return nil, err
	}
	labelID := labelElement["id"].(string)
	appendBoundElement(normalizedParent, labelID, "text")
	return []Element{normalizedParent, labelElement}, nil
}

type labelSpec struct {
	id            string
	text          string
	fontSize      float64
	hasFontSize   bool
	fontFamily    float64
	hasFontFamily bool
	strokeColor   string
	textAlign     string
	verticalAlign string
}

func parseLabelSpec(raw any) (labelSpec, bool, error) {
	switch v := raw.(type) {
	case string:
		if v == "" {
			return labelSpec{}, false, nil
		}
		return labelSpec{text: v}, true, nil
	case map[string]any:
		text, _ := v["text"].(string)
		if text == "" {
			return labelSpec{}, false, nil
		}
		spec := labelSpec{
			id:            stringField(v, "id"),
			text:          text,
			strokeColor:   stringField(v, "strokeColor"),
			textAlign:     stringField(v, "textAlign"),
			verticalAlign: stringField(v, "verticalAlign"),
		}
		if rawSize, exists := v["fontSize"]; exists && rawSize != nil {
			spec.fontSize = number(rawSize, 18)
			spec.hasFontSize = true
		}
		if rawFamily, exists := v["fontFamily"]; exists && rawFamily != nil {
			spec.fontFamily = number(rawFamily, 5)
			spec.hasFontFamily = true
		}
		return spec, true, nil
	default:
		return labelSpec{}, false, fmt.Errorf("label must be a string or object with a text field")
	}
}

func buildBoundTextElement(parent Element, spec labelSpec) (Element, error) {
	parentID, _ := parent["id"].(string)
	parentType, _ := parent["type"].(string)
	labelID := strings.TrimSpace(spec.id)
	if labelID == "" {
		labelID = parentID + "-label"
	}

	fontSize := float64(18)
	if parentType == "arrow" || parentType == "line" {
		fontSize = 14
	}
	if spec.hasFontSize {
		fontSize = spec.fontSize
	}
	fontFamily := float64(5)
	if spec.hasFontFamily {
		fontFamily = spec.fontFamily
	}
	strokeColor := spec.strokeColor
	if strokeColor == "" {
		strokeColor = stringField(parent, "strokeColor")
	}
	if strokeColor == "" {
		strokeColor = "#1e1e1e"
	}
	textAlign := spec.textAlign
	if textAlign == "" {
		textAlign = "center"
	}
	verticalAlign := spec.verticalAlign
	if verticalAlign == "" {
		verticalAlign = "middle"
	}

	width, height := estimateTextDimensions(spec.text, fontSize, 1.25)
	centerX, centerY := elementCenter(parent)

	labelElement := Element{
		"id":            labelID,
		"type":          "text",
		"x":             centerX - width/2,
		"y":             centerY - height/2,
		"width":         width,
		"height":        height,
		"text":          spec.text,
		"originalText":  spec.text,
		"fontSize":      fontSize,
		"fontFamily":    fontFamily,
		"textAlign":     textAlign,
		"verticalAlign": verticalAlign,
		"strokeColor":   strokeColor,
		"containerId":   parentID,
		"autoResize":    true,
		"lineHeight":    float64(1.25),
	}
	return normalizeElement(labelElement)
}

func elementCenter(element Element) (float64, float64) {
	x := number(element["x"], 0)
	y := number(element["y"], 0)
	typeName, _ := element["type"].(string)
	if typeName == "arrow" || typeName == "line" {
		if points := parsePoints(element["points"]); len(points) >= 2 {
			first := points[0]
			last := points[len(points)-1]
			return x + (first[0]+last[0])/2, y + (first[1]+last[1])/2
		}
	}
	width := number(element["width"], 160)
	height := number(element["height"], 100)
	return x + width/2, y + height/2
}

func normalizeArrowShorthandBindings(element Element) {
	typeName, _ := element["type"].(string)
	if typeName != "arrow" {
		return
	}
	convertBindingShorthand(element, "start", "startBinding")
	convertBindingShorthand(element, "end", "endBinding")
	fillBindingDefaults(element, "startBinding")
	fillBindingDefaults(element, "endBinding")
}

func convertBindingShorthand(element Element, shorthandKey string, bindingKey string) {
	raw, exists := element[shorthandKey]
	if !exists {
		return
	}
	delete(element, shorthandKey)
	if raw == nil {
		element[bindingKey] = nil
		return
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return
	}
	targetID := stringField(m, "id")
	if targetID == "" {
		targetID = stringField(m, "elementId")
	}
	if targetID == "" {
		return
	}
	binding := map[string]any{
		"elementId": targetID,
		"focus":     number(m["focus"], 0),
		"gap":       number(m["gap"], 1),
	}
	if fp, hasFP := m["fixedPoint"]; hasFP && fp != nil {
		binding["fixedPoint"] = cloneValue(fp)
	}
	element[bindingKey] = binding
}

func fillBindingDefaults(element Element, bindingKey string) {
	m, ok := element[bindingKey].(map[string]any)
	if !ok || m == nil {
		return
	}
	if stringField(m, "elementId") == "" {
		if id := stringField(m, "id"); id != "" {
			m["elementId"] = id
			delete(m, "id")
		}
	}
	setDefault(m, "focus", float64(0))
	setDefault(m, "gap", float64(1))
}

func syncSceneBindings(elements []Element) {
	byID := make(map[string]Element, len(elements))
	for _, element := range elements {
		if id := stringField(element, "id"); id != "" {
			byID[id] = element
		}
	}
	for _, element := range elements {
		id := stringField(element, "id")
		typeName := stringField(element, "type")
		if typeName == "text" {
			if containerID := stringField(element, "containerId"); containerID != "" {
				if container, exists := byID[containerID]; exists {
					appendBoundElement(container, id, "text")
				}
			}
		}
		if typeName == "arrow" {
			for _, key := range []string{"startBinding", "endBinding"} {
				if binding, ok := element[key].(map[string]any); ok {
					if targetID := stringField(binding, "elementId"); targetID != "" {
						if target, exists := byID[targetID]; exists {
							appendBoundElement(target, id, "arrow")
						}
					}
				}
			}
		}
	}
}

func appendBoundElement(parent Element, childID string, childType string) {
	existing, _ := parent["boundElements"].([]any)
	for _, item := range existing {
		if m, ok := item.(map[string]any); ok && stringField(m, "id") == childID {
			return
		}
	}
	parent["boundElements"] = append(existing, map[string]any{
		"id":   childID,
		"type": childType,
	})
}

func removeBoundElement(parent Element, childID string) {
	existing, ok := parent["boundElements"].([]any)
	if !ok || len(existing) == 0 {
		return
	}
	kept := make([]any, 0, len(existing))
	for _, item := range existing {
		if m, ok := item.(map[string]any); ok && stringField(m, "id") == childID {
			continue
		}
		kept = append(kept, item)
	}
	if len(kept) == 0 {
		parent["boundElements"] = nil
		return
	}
	parent["boundElements"] = kept
}

func findBoundTextIndex(elements []Element, parentID string) int {
	for i, element := range elements {
		if stringField(element, "type") == "text" && stringField(element, "containerId") == parentID {
			return i
		}
	}
	return -1
}

func parsePoints(raw any) [][2]float64 {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	points := make([][2]float64, 0, len(items))
	for _, item := range items {
		pair, ok := item.([]any)
		if !ok || len(pair) < 2 {
			continue
		}
		points = append(points, [2]float64{number(pair[0], 0), number(pair[1], 0)})
	}
	return points
}

func pointsDimensions(points [][2]float64) (float64, float64) {
	if len(points) == 0 {
		return 120, 0
	}
	minX, maxX := points[0][0], points[0][0]
	minY, maxY := points[0][1], points[0][1]
	for _, pt := range points[1:] {
		minX = math.Min(minX, pt[0])
		maxX = math.Max(maxX, pt[0])
		minY = math.Min(minY, pt[1])
		maxY = math.Max(maxY, pt[1])
	}
	return math.Abs(maxX - minX), math.Abs(maxY - minY)
}

func stringField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}
