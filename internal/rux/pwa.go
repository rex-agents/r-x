package rux

// The installable web app (docs/rux/notifications.md): the manifest, in the theme's colors; the
// service worker, stamped with the app shell's version so a new build takes over; and the
// home-screen icons, drawn from the authority's mascot (the T-rex until there's one).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// defaultBG is the default theme's background, which the page's theme-color meta also uses.
const defaultBG = "#1a1512"

// shellVersion is a hash of the embedded web app: the service worker's cache name, so every
// build that changes a file installs a new worker and drops the old cache.
var shellVersion = sync.OnceValue(func() string {
	h := sha256.New()
	fs.WalkDir(webFS, "web", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, _ := webFS.ReadFile(path)
		h.Write([]byte(path))
		h.Write(b)
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:12]
})

// themeColors are the theme's background and accent, for the manifest and icons.
func (s *server) themeColors() (bg, accent string) {
	t := loadTheme(s.dataDir)
	if t.IsDefault() {
		return defaultBG, "#f0965f"
	}
	r := t.Resolve()
	return cmpOr(r["bg"], defaultBG), cmpOr(r["accent"], "#f0965f")
}

func (s *server) withAppName(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			next.ServeHTTP(w, r)
			return
		}
		page, _ := webFS.ReadFile("web/index.html")
		name := html.EscapeString(s.authName())
		page = bytes.Replace(page, []byte("<title>Work</title>"), []byte("<title>"+name+"</title>"), 1)
		page = bytes.Replace(page, []byte(`name="apple-mobile-web-app-title" content="Work"`), []byte(`name="apple-mobile-web-app-title" content="`+name+`"`), 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(page)
	})
}

func (s *server) handleManifest(w http.ResponseWriter, r *http.Request) {
	bg, _ := s.themeColors()
	name := s.authName()
	m := map[string]any{
		"id": "./", "name": name, "short_name": name,
		"description": "Your authority's agents: the lead, projects and threads, from your phone.",
		"start_url":   "./", "scope": "./", "display": "standalone", "orientation": "any",
		"background_color": bg, "theme_color": bg,
		"icons": []map[string]string{
			{"src": "icons/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any"},
			{"src": "icons/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any"},
			{"src": "icons/maskable-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"},
			{"src": "icon.svg", "sizes": "any", "type": "image/svg+xml", "purpose": "any"},
		},
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(m)
}

func (s *server) handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	b, err := webFS.ReadFile("web/sw.js")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	b = bytes.ReplaceAll(b, []byte("__RUX_SHELL_VERSION__"), []byte(shellVersion()))
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache") // the browser checks for a new worker on every load
	w.Header().Set("Service-Worker-Allowed", "/")
	w.Write(b)
}

// icon sizes by file: the manifest's, and iOS's apple-touch-icon (180, opaque).
var iconFiles = map[string]struct {
	size     int
	maskable bool
}{
	"icon-192.png": {192, false}, "icon-512.png": {512, false}, "maskable-512.png": {512, true},
	"apple-touch-icon.png": {180, false}, "apple-touch-icon-precomposed.png": {180, false},
}

type iconKey struct {
	file, mascot, bg string
}

var iconCache sync.Map // iconKey → []byte

func (s *server) handleIcon(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if file == "" {
		file = strings.TrimPrefix(r.URL.Path, "/")
	}
	spec, ok := iconFiles[file]
	if !ok {
		http.NotFound(w, r)
		return
	}
	m := loadMascot(s.dataDir)
	if m == nil {
		m = &authapi.Mascot{Mask: trexMask, Colors: defaultMascotColors}
	}
	bg, _ := s.themeColors()
	mk, _ := json.Marshal(m)
	key := iconKey{file, string(mk), bg}
	b, ok := iconCache.Load(key)
	if !ok {
		var buf bytes.Buffer
		png.Encode(&buf, renderIcon(spec.size, spec.maskable, m, bg))
		b, _ = iconCache.LoadOrStore(key, buf.Bytes())
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Length", strconv.Itoa(len(b.([]byte))))
	w.Write(b.([]byte))
}

func parseHex(c string) color.NRGBA {
	v, err := strconv.ParseUint(strings.TrimPrefix(c, "#"), 16, 32)
	if err != nil || len(c) != 7 {
		return color.NRGBA{0x31, 0x34, 0x38, 255}
	}
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

// renderIcon draws the mascot's dots, as the web app's mascotCanvas does (light from the top
// left, the three colours as a diagonal gradient), centred on the theme's background. A
// maskable icon keeps the art inside the middle 60%, the safe zone launchers crop to.
func renderIcon(size int, maskable bool, m *authapi.Mascot, bgHex string) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	bg := parseHex(bgHex)
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = bg.R, bg.G, bg.B, 255
	}
	mask := m.Mask
	W, H := 0, len(mask)
	for _, row := range mask {
		W = max(W, len(row))
	}
	// The drawn part: the bounding box of the dots.
	x0, y0, x1, y1 := W, H, -1, -1
	for y, row := range mask {
		for x := 0; x < len(row); x++ {
			if row[x] == '#' {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	if x1 < 0 {
		return img
	}
	cols, rows := float64(x1-x0+1), float64(y1-y0+1)
	box := float64(size) * 0.78
	if maskable {
		box = float64(size) * 0.58
	}
	cw := math.Min(box/cols, box/(rows*2)) // a cell is twice as tall as it's wide
	ch := cw * 2
	ox := (float64(size) - cols*cw) / 2
	oy := (float64(size) - rows*ch) / 2
	stops := [3]color.NRGBA{}
	for i := range stops {
		c := defaultMascotColors[i]
		if len(m.Colors) == 3 {
			c = m.Colors[i]
		}
		stops[i] = parseHex(c)
	}
	mix := func(a, b color.NRGBA, t float64) [3]float64 {
		return [3]float64{float64(a.R) + (float64(b.R)-float64(a.R))*t, float64(a.G) + (float64(b.G)-float64(a.G))*t, float64(a.B) + (float64(b.B)-float64(a.B))*t}
	}
	for y, row := range mask {
		for x := 0; x < len(row); x++ {
			if row[x] != '#' {
				continue
			}
			fx, fy := float64(x)/float64(W), float64(y)/float64(H)
			light := 1 - (0.65*fx + 0.55*fy)
			lvl := max(1, min(4, int(math.Floor(light*5.2))))
			t := math.Max(0, math.Min(1, 0.55*fx+0.45*fy))
			var c [3]float64
			if t < 0.5 {
				c = mix(stops[0], stops[1], t*2)
			} else {
				c = mix(stops[1], stops[2], (t-0.5)*2)
			}
			// A solid block per cell, so the silhouette reads at 48px; the page's light falloff
			// darkens the far cells a little.
			shade := 0.78 + 0.22*float64(lvl)/4
			c = [3]float64{c[0] * shade, c[1] * shade, c[2] * shade}
			cx := ox + (float64(x-x0)+0.5)*cw
			cy := oy + (float64(y-y0)+0.5)*ch
			block(img, cx, cy, cw*0.5+0.4, ch*0.5+0.4, c) // a hair of overlap: no seams
		}
	}
	return img
}

// block blends an antialiased rectangle (4×4 samples a pixel), half-width hw and half-height
// hh around (cx, cy), onto img.
func block(img *image.NRGBA, cx, cy, hw, hh float64, c [3]float64) {
	b := img.Bounds()
	for py := max(b.Min.Y, int(cy-hh-1)); py <= min(b.Max.Y-1, int(cy+hh+1)); py++ {
		for px := max(b.Min.X, int(cx-hw-1)); px <= min(b.Max.X-1, int(cx+hw+1)); px++ {
			n := 0
			for sy := 0; sy < 4; sy++ {
				for sx := 0; sx < 4; sx++ {
					dx, dy := float64(px)+(float64(sx)+0.5)/4-cx, float64(py)+(float64(sy)+0.5)/4-cy
					if math.Abs(dx) <= hw && math.Abs(dy) <= hh {
						n++
					}
				}
			}
			if n == 0 {
				continue
			}
			a := float64(n) / 16
			i := img.PixOffset(px, py)
			for k := 0; k < 3; k++ {
				img.Pix[i+k] = uint8(math.Round(float64(img.Pix[i+k])*(1-a) + c[k]*a))
			}
		}
	}
}

// handleNextManifest makes the next-generation app (/next/) installable as an app of its own,
// beside the classic one: its own id and scope, the same mascot icons.
func (s *server) handleNextManifest(w http.ResponseWriter, r *http.Request) {
	const bg = "#0e1116" // the Midnight theme's background; the page sets theme-color live
	name := s.authName()
	m := map[string]any{
		"id": "/next/", "name": name, "short_name": name,
		"description": "Your agents, your workspace: threads, the lead, an IDE and a terminal.",
		"start_url":   "/next/", "scope": "/next/", "display": "standalone", "orientation": "any",
		"background_color": bg, "theme_color": bg,
		"icons": []map[string]string{
			{"src": "/icons/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any"},
			{"src": "/icons/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any"},
			{"src": "/icons/maskable-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"},
		},
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(m)
}
