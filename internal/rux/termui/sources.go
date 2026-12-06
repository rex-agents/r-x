package termui

// A workspace's data sources, as the renderer sees them (internal/rux/wsdata; the web's twin is
// web/src/data/runtime.ts). Every frame, before drawing, the workspace's sources are computed into
// json-render state from what the host has fetched:
//   /data/<name>     the source's value (with "history": [{at, value}], the last n)
//   /sources/<name>  {status: loading|ready|error|waiting, error?, updated?}
// The host fetches (tuinext/sources.go polls each source's read); it answers the reads through
// Data's optional Reader. Without one, sources stay loading.

import (
	"time"

	"github.com/rex-agents/r-x/internal/rux/wsdata"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// Reader is what a host that fetches sources' reads adds to Data: a read's latest answer by URL
// (loaded: it answered at least once; err: the last attempt failed; at: when it last loaded).
type Reader interface {
	Read(url string) (data any, loaded bool, err string, at time.Time)
}

// history is one source's samples, and the load the last one came from.
type history struct {
	stamp   time.Time
	samples []any
}

// Manifest is the data catalog (guide.json's "data"), or nil.
func (c *Ctx) Manifest() *wsdata.Manifest {
	if c.Guide == nil {
		return nil
	}
	return c.Guide.Data
}

// ComputeSources writes ws's sources into state from what the host has read.
func (c *Ctx) ComputeSources(ws wsspec.Workspace) {
	man := c.Manifest()
	if man == nil || len(ws.Sources) == 0 {
		return
	}
	rd, _ := c.Data.(Reader)
	if c.hist == nil {
		c.hist = map[string]*history{}
	}
	get := c.State.Get
	vals := map[string]any{}
	states := map[string]map[string]any{}
	stamps := map[string]time.Time{}
	for _, name := range wsdata.Order(ws.Sources) {
		s := ws.Sources[name]
		var base any
		var st map[string]any
		if s.Get != "" {
			u, ok := man.ReadURL(s, get)
			var data any
			var loaded bool
			var errText string
			var at time.Time
			if ok && rd != nil {
				data, loaded, errText, at = rd.Read(u)
			}
			switch {
			case !ok:
				st = map[string]any{"status": "waiting"}
			case !loaded:
				st = map[string]any{"status": "loading"}
			case errText != "":
				st = map[string]any{"status": "error", "error": errText}
				if data != nil {
					base = wsdata.Pointer(data, man.Reads[s.Get].At)
				}
				stamps[name] = at
			default:
				base = wsdata.Pointer(data, man.Reads[s.Get].At)
				st = map[string]any{"status": "ready", "updated": at.UTC().Format(time.RFC3339)}
				stamps[name] = at
			}
		} else {
			base, st, stamps[name] = vals[s.From], states[s.From], stamps[s.From]
		}
		var v any
		if base != nil {
			v = wsdata.Apply(base, s, get)
		}
		if s.History > 0 {
			key := ws.Name + "\x00" + name
			h := c.hist[key]
			if h == nil {
				h = &history{}
				c.hist[key] = h
			}
			if at := stamps[name]; v != nil && !at.IsZero() && !at.Equal(h.stamp) {
				h.stamp = at
				h.samples = append(h.samples, map[string]any{"at": at.UTC().Format(time.RFC3339Nano), "value": v})
				if len(h.samples) > s.History {
					h.samples = h.samples[len(h.samples)-s.History:]
				}
			}
			v = append([]any{}, h.samples...)
		}
		vals[name], states[name] = v, st
		c.State.Set("/data/"+name, v)
		c.State.Set("/sources/"+name, st)
	}
}
