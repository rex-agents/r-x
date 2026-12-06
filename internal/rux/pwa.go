package rux

// The installable web app (docs/rux/notifications.md): the manifest, in the theme's colors, which
// opens the /next app; its service worker (web/public/sw.js in the repo, built into web/next),
// stamped with the app shell's version so a new build takes over; and the home-screen icons:
// the rux prompt (icon.svg) in the theme's accent on its background.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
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

func (s *server) handleManifest(w http.ResponseWriter, r *http.Request) {
	bg, _ := s.themeColors()
	name := s.authName()
	// The id stays "/" (what start_url "./" made it before /next), so an installed app is the
	// same app, only opening /next now.
	m := map[string]any{
		"id": "/", "name": name, "short_name": name,
		"description": "Your authority's agents: the lead, projects and threads, from your phone.",
		"start_url":   pushAppURL, "scope": pushAppURL, "display": "standalone", "orientation": "any",
		"background_color": bg, "theme_color": bg,
		"icons": []map[string]string{
			{"src": "/icons/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any"},
			{"src": "/icons/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any"},
			{"src": "/icons/maskable-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"},
			{"src": "/icon.svg", "sizes": "any", "type": "image/svg+xml", "purpose": "any"},
		},
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(m)
}

func (s *server) handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	b, err := webFS.ReadFile("web/next/sw.js")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	b = bytes.ReplaceAll(b, []byte("__RUX_SHELL_VERSION__"), []byte(shellVersion()))
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")   // the browser checks for a new worker on every load
	w.Header().Set("Service-Worker-Allowed", "/") // one registration at "/": /next and what it links to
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
	file, bg, accent string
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
	bg, accent := s.themeColors()
	key := iconKey{file, bg, accent}
	b, ok := iconCache.Load(key)
	if !ok {
		var buf bytes.Buffer
		png.Encode(&buf, renderIcon(spec.size, spec.maskable, bg, accent))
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

// renderIcon draws icon.svg's prompt, a ">" and a "_", in the accent on a square of the theme's
// background (opaque and full-bleed: launchers round the corners themselves). It works in
// icon.svg's 512 units. A maskable icon draws it smaller, inside the middle of the square that
// launchers keep whatever shape they crop to.
func renderIcon(size int, maskable bool, bgHex, accentHex string) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	bg, fg := parseHex(bgHex), parseHex(accentHex)
	scale := 1.0
	if maskable {
		scale = 0.8
	}
	// icon.svg's chevron, stroked (40 wide, square caps, a mitred tip) as a polygon, and the
	// underscore.
	chevron := [][2]float64{{111.8, 171.6}, {206, 256}, {111.8, 340.4}, {138.4, 370.2}, {266, 256}, {138.4, 141.8}}
	inside := func(x, y float64) bool {
		if x >= 272 && x <= 376 && y >= 312 && y <= 352 {
			return true
		}
		in := false
		for i, j := 0, len(chevron)-1; i < len(chevron); j, i = i, i+1 {
			a, b := chevron[i], chevron[j]
			if (a[1] > y) != (b[1] > y) && x < (b[0]-a[0])*(y-a[1])/(b[1]-a[1])+a[0] {
				in = !in
			}
		}
		return in
	}
	const n = 4 // samples a side, per pixel
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			hit := 0
			for sy := 0; sy < n; sy++ {
				for sx := 0; sx < n; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/n) * 512 / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/n) * 512 / float64(size)
					if inside(256+(x-256)/scale, 256+(y-256)/scale) {
						hit++
					}
				}
			}
			a := float64(hit) / (n * n)
			i := img.PixOffset(px, py)
			img.Pix[i] = uint8(math.Round(float64(bg.R)*(1-a) + float64(fg.R)*a))
			img.Pix[i+1] = uint8(math.Round(float64(bg.G)*(1-a) + float64(fg.G)*a))
			img.Pix[i+2] = uint8(math.Round(float64(bg.B)*(1-a) + float64(fg.B)*a))
			img.Pix[i+3] = 255
		}
	}
	return img
}
