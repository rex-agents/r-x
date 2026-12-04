// Command kitpreview expands the ui-kit spike's screens (internal/rux/uikit/screens) and writes
// each as a standalone page drawn by web/kit.js, plus its terminal rendering, for screenshots and
// side-by-side comparison with the real web app.
//
//	go run ./internal/rux/uikit/cmd/kitpreview -out /tmp/kit
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/uikit"
)

var page = template.Must(template.New("p").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<title>{{.Title}} · rux-ui/2</title>
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600;700&family=JetBrains+Mono:wght@400;500;700&display=swap">
<link rel="stylesheet" href="tokens.css"><link rel="stylesheet" href="kit.css">
<style>html, body { margin: 0; height: 100%; background: var(--bg); }</style>
</head><body>
<script type="application/json" id="doc">{{.JSON}}</script>
<script src="kit.js"></script>
<script>addEventListener("error", (e) => { document.body.prepend(Object.assign(document.createElement("pre"), { textContent: "kit error: " + e.message + " " + e.lineno, style: "color:#ff8175;padding:16px" })); });
try { document.body.append(ruxKit.render(JSON.parse(document.getElementById("doc").textContent), { onAction: (a, p) => console.log("action", a, p), onGo: (h) => console.log("go", h) })); } catch (e) { document.body.prepend(Object.assign(document.createElement("pre"), { textContent: "kit error: " + e.stack, style: "color:#ff8175;padding:16px" })); }</script>
</body></html>
`))

func main() {
	out := flag.String("out", "kit-preview", "where to write the pages")
	screens := flag.String("screens", "internal/rux/uikit/screens", "the screen documents")
	web := flag.String("web", "internal/rux/web", "where kit.js and kit.css are")
	width := flag.Int("text-width", 100, "columns for the terminal rendering")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	must(os.WriteFile(filepath.Join(*out, "tokens.css"), []byte(uikit.TokensCSS()), 0o644))
	for _, f := range []string{"kit.js", "kit.css"} {
		b, err := os.ReadFile(filepath.Join(*web, f))
		must(err)
		must(os.WriteFile(filepath.Join(*out, f), b, 0o644))
	}
	files, _ := filepath.Glob(filepath.Join(*screens, "*.json"))
	var index strings.Builder
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		b, err := os.ReadFile(f)
		must(err)
		d, err := uikit.Parse(b)
		must(err)
		e, err := uikit.Default.Expand(d)
		if err != nil {
			log.Fatalf("%s:\n%v", f, err)
		}
		j, _ := json.Marshal(e)
		w, err := os.Create(filepath.Join(*out, name+".html"))
		must(err)
		must(page.Execute(w, map[string]any{"Title": e.Title, "JSON": template.JS(j)}))
		w.Close()
		must(os.WriteFile(filepath.Join(*out, name+".expanded.json"), j, 0o644))
		must(os.WriteFile(filepath.Join(*out, name+".txt"), []byte(uikit.Text(e, *width)), 0o644))
		fmt.Fprintf(&index, "%s\t%d bytes of DSL → %d bytes expanded\n", name, len(b), len(j))
	}
	fmt.Print(index.String())
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
