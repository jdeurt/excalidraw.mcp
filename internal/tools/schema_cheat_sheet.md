# Excalidraw MCP Schema & Drawing Cheat Sheet

Call `read_me` once before creating or editing diagrams. Use `add_elements`, `update_elements`, `delete_elements`, `replace_scene`, `open_scene`, `get_scene`, and `clear_scene` to mutate the live scene.

## Color Palette (consistent Excalidraw defaults)

### Primary Stroke Colors
| Name | Hex | Use |
| --- | --- | --- |
| Charcoal | `#1e1e1e` | Default text and strokes |
| Blue | `#1971c2` | Primary actions, links, series 1 |
| Amber | `#e67700` | Warnings, highlights, storage |
| Green | `#2b8a3e` | Success, outputs, active state |
| Red | `#e03131` | Errors, critical, alerts |
| Purple | `#6741d9` | Processing, servers, logic |
| Pink | `#c2255c` | User edits, secondary accents |
| Cyan | `#0c8599` | Export, info, integrations |

### Pastel Shape Fills
| Color | Hex | Good For |
| --- | --- | --- |
| Light Blue | `#a5d8ff` | Inputs, sources, primary nodes |
| Light Green | `#b2f2bb` | Success, outputs, completed |
| Light Orange | `#ffd8a8` | Warnings, pending, external |
| Light Purple | `#d0bfff` | Processing, servers, middleware |
| Light Red | `#ffc9c9` | Errors, alerts |
| Light Yellow | `#fff3bf` | Notes, persistence, decisions |
| Light Teal | `#c3fae8` | Storage, memory, exports |
| Light Pink | `#ffdeeb` | Manual edits, analytics |

### Background Zones (use `opacity: 30`–`35` for layered diagrams)
- Blue zone: `#dbe4ff` (UI / frontend layer)
- Purple zone: `#e5dbff` (Logic / server layer)
- Green zone: `#d3f9d8` (Data / storage layer)

## Element Schema

### Defaults (omitted fields are filled automatically)
`strokeColor="#1b1b1f"`, `backgroundColor="transparent"`, `fillStyle="solid"`, `strokeWidth=2`, `roughness=1`, `opacity=100`, `fontFamily=5` (Excalifont). Canvas background is white.

### Labeled Shapes (PREFERRED — text lives inside the shape)
Add `label` directly on any `rectangle`, `diamond`, or `ellipse`. Do NOT place separate unbound `text` elements on top of boxes.

```json
{
  "type": "rectangle",
  "id": "codex",
  "x": 80,
  "y": 140,
  "width": 220,
  "height": 100,
  "roundness": { "type": 3 },
  "backgroundColor": "#a5d8ff",
  "strokeColor": "#1971c2",
  "label": { "text": "Codex Agent\n(MCP client)", "fontSize": 18 }
}
```

- The server expands `label` into a canonical bound text element (`id: "<parentId>-label"`, `containerId: "<parentId>"`) and links it in `boundElements`.
- The browser measures real font metrics, wraps and centers text inside the shape, and moves the label automatically when the user drags the shape.

### Labeled & Bound Arrows (PREFERRED)
Add `label` directly on an `arrow` (or `line`), and bind endpoints to shape IDs using `start` / `end` (or native `startBinding` / `endBinding`):

```json
{
  "type": "arrow",
  "id": "arrow-1",
  "x": 300,
  "y": 190,
  "points": [[0, 0], [180, 0]],
  "strokeColor": "#1971c2",
  "start": { "id": "codex", "fixedPoint": [1, 0.5] },
  "end": { "id": "server", "fixedPoint": [0, 0.5] },
  "label": { "text": "POST /mcp", "fontSize": 14 }
}
```

- `fixedPoint` anchors: top=`[0.5, 0]`, bottom=`[0.5, 1]`, left=`[0, 0.5]`, right=`[1, 0.5]`.
- `points` are `[dx, dy]` offsets relative to the arrow's `(x, y)`. `width` and `height` are derived from `points` if omitted.
- Keep labeled arrows long enough for their text (at least 150–180 px horizontally for short labels) or keep labels concise so arrow text never overlaps neighboring boxes.

### Standalone Text (titles and section headers only)

```json
{ "type": "text", "id": "title", "x": 80, "y": 40, "text": "System Architecture", "fontSize": 26, "strokeColor": "#1e1e1e" }
```

- `x` is the left edge of the text.
- Updating `text` or `fontSize` via `update_elements` automatically refreshes `originalText`, `width`, and `height`; the browser also re-measures exact font bounds on sync.

## Editing & Deleting Rules

- `update_elements` takes `patches: [{ "id": "...", "changes": { ... } }]` (never `updates`).
- To edit a shape or arrow label, patch `label` on the parent ID:
  `{ "patches": [{ "id": "codex", "changes": { "label": { "text": "Updated Label" } } }] }`
  Pass `"label": null` to remove a bound label.
- `delete_elements` takes `ids: ["..."]` and automatically cascade-deletes bound labels and clears dangling arrow bindings.
- Never reuse a deleted element ID for a replacement element; assign a fresh ID.
- Pass `expectedRevision` (from `get_scene` or the prior mutation response's `structuredContent.revision`) when editing concurrently with a human in the browser.

## Layout, Sizing & Visual Polish

- **Font size floor**: titles >= 20, shape labels >= 16–18, arrow labels/annotations >= 14. Never use `fontSize` below 14.
- **Shape sizing**: minimum `120x60` for short single-line labels; `220-260 x 95-110` for two-line labels so text has breathing room.
- **Spacing**: leave >= 40 px between boxes for unlabeled arrows and >= 150–180 px for labeled arrows. For parallel bidirectional arrows between two boxes, separate them vertically by >= 44 px so their labels do not collide.
- **Z-order**: emit background zones first, then shapes, then arrows, then foreground annotations.
- **Auto-fit viewport**: the live browser canvas automatically fits all visible elements on incoming updates (capped at 100% zoom with a 15% margin), so focus on clean relative coordinates rather than manual viewport pan/zoom.
