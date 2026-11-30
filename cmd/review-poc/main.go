// Command review-poc is a spike of the review host (see
// docs/research/leaf-and-review-host.md): a reverse proxy in front of a dev
// server that injects an annotation overlay and collects feedback.
//
//	review-poc --target http://127.0.0.1:5173 [--listen 127.0.0.1:7788] [--token auto|none|TOKEN] [--out notes.jsonl]
//	review-poc --demo   # serves a sample shop page as the target
//
// Each note is appended to --out as JSON and printed as the message an
// agent's thread would receive.
package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync"

	"github.com/rex-agents/r-x/internal/review"
)

//go:embed demo.html
var demoPage []byte

func main() {
	target := flag.String("target", "", "dev server URL to proxy")
	listen := flag.String("listen", "127.0.0.1:7788", "address to serve the review host on")
	token := flag.String("token", "auto", `review token: "auto" (random), "none" (tailnet-only use), or a value`)
	out := flag.String("out", "review-notes.jsonl", "file to append notes to")
	demo := flag.Bool("demo", false, "serve a sample page as the target")
	flag.Parse()

	if *demo {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatal(err)
		}
		go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(demoPage)
		}))
		*target = "http://" + ln.Addr().String()
	}
	if *target == "" {
		log.Fatal("give --target URL or --demo")
	}
	up, err := url.Parse(*target)
	if err != nil || up.Host == "" {
		log.Fatalf("bad --target %q", *target)
	}
	switch *token {
	case "auto":
		*token = review.NewToken()
	case "none":
		*token = ""
	}
	f, err := os.OpenFile(*out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	var mu sync.Mutex
	s := &review.Server{Target: up, Token: *token, Deliver: func(fb review.Feedback) error {
		mu.Lock()
		defer mu.Unlock()
		if err := json.NewEncoder(f).Encode(fb); err != nil {
			return err
		}
		fmt.Printf("\n===== message for the agent =====\n%s\n", fb.Message())
		return nil
	}}
	link := "http://" + *listen + "/"
	if *token != "" {
		link += "?review_token=" + *token
	}
	fmt.Printf("review host for %s\nopen: %s\nnotes: %s\n", up, link, *out)
	log.Fatal(http.ListenAndServe(*listen, s.Handler()))
}
