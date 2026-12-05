package termui

// Inline widgets: a json-render spec drawn inside a conversation rather than as a panel, the
// way Claude Code shows a tool's output under its call. An agent's reply that carries a spec
// (a rux ui card, or a fenced ```json-render block) is drawn with the same components as a
// workspace, at the conversation's width and the spec's natural height; blocks that fill a
// panel get a fixed height instead.

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/uispec"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// InlineFill is the height a filling block (a list, a chat, a split view) gets inline.
const InlineFill = 12

// Inline draws spec ({root, elements}, or a panel {title, spec}) w columns wide. The widget's
// state is its own; c's theme and data are used.
func (c *Ctx) Inline(raw []byte, w int) (string, error) {
	var probe struct {
		Title string          `json:"title"`
		Spec  json.RawMessage `json:"spec"`
	}
	json.Unmarshal(raw, &probe)
	if len(probe.Spec) > 0 {
		raw = probe.Spec
	}
	var s wsspec.Spec
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", err
	}
	if _, ok := s.Elements[s.Root]; !ok {
		return "", errors.New("the spec has no root element")
	}
	ic := &Ctx{Theme: c.Theme, Size: c.Size, State: NewState(), Data: c.Data, Guide: c.Guide, Local: map[string]int{}, nodes: map[string]*node{}, groups: map[string]string{}}
	ic.panel, ic.spec = "inline", &s
	h := InlineFill
	if !ic.fills(s.Root) {
		h = 200
	}
	lines := ic.el(s.Root, w, h, 0)
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if probe.Title != "" {
		lines = append([]string{ic.accent("◆ ") + probe.Title}, lines...)
	}
	return strings.Join(lines, "\n"), nil
}

// TakesInline reports whether a spec is for the /next catalog rather than rux ui's: every
// block is a /next block and at least one isn't a rux ui component. Specs both could draw stay
// with rux ui.
func TakesInline(raw []byte) bool {
	var probe struct {
		Spec     json.RawMessage `json:"spec"`
		Elements map[string]struct {
			Type string `json:"type"`
		} `json:"elements"`
	}
	if json.Unmarshal(raw, &probe) != nil {
		return false
	}
	if len(probe.Spec) > 0 {
		return TakesInline(probe.Spec)
	}
	other := false
	for _, e := range probe.Elements {
		if !Has(e.Type) {
			return false
		}
		if !uispec.Known(e.Type) {
			other = true
		}
	}
	return other
}
