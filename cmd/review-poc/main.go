// Command review-poc runs internal/review's host on its own, without rux, for trying the overlay
// on a dev server (docs/rux/review.md describes the real thing):
//
//	review-poc --target http://127.0.0.1:5173 [--listen 127.0.0.1:7788] [--public]
//	review-poc --demo   # serves a sample shop page as the target
//	review-poc --demo --shots /tmp/shots   # and saves a screenshot of each note
//	review-poc --sim [--shots DIR]         # an iOS simulator review against a fake rox-simd
//
// Without --public anyone who can reach the listener reviews (local mode). With --public it
// prints a one-device reviewer link instead. Each note is printed as the agent would get it.
package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/rex-agents/r-x/internal/review"
	"github.com/rex-agents/r-x/internal/sim/simdfake"
)

//go:embed demo.html
var demoPage []byte

func main() {
	target := flag.String("target", "", "dev server URL to review")
	listen := flag.String("listen", "127.0.0.1:7788", "address to serve the review host on")
	public := flag.Bool("public", false, "require a reviewer link (as on a funnel) instead of trusting everyone")
	demo := flag.Bool("demo", false, "serve a sample page as the target")
	shots := flag.String("shots", "", "save a screenshot of each note in this directory (needs Chromium or Chrome)")
	simDemo := flag.Bool("sim", false, "review a fake iOS simulator (internal/sim/simdfake) instead of a web page")
	flag.Parse()

	var rv review.Review
	if *simDemo {
		fake := simdfake.New()
		fake.Animate(time.Second) // the status bar clock ticks, so the stream has frames to show
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatal(err)
		}
		go http.Serve(ln, fake.Handler())
		*target = "http://" + ln.Addr().String()
		rv = review.Review{Kind: review.KindSim, Device: "FAKE-IPHONE-17-PRO", DeviceName: "iPhone 17 Pro (fake)"}
	}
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
	up, err := url.Parse(*target)
	if err != nil || up.Host == "" {
		log.Fatal("give --target URL or --demo")
	}
	port, _ := strconv.Atoi(up.Port())
	mem := review.NewMemory()
	mem.OnNote = func(f review.Feedback) {
		fmt.Printf("\n===== note for the queue =====\n%s\n", f.Message())
	}
	rv.ID, rv.Title, rv.AppPort = "demo", "Demo", port
	if rv.IsSim() {
		rv.Title, rv.AppPort = "Settings on iPhone", 0
	}
	mem.Add(rv, up)
	h := &review.Host{Mode: review.Local, Reviews: mem, LocalName: "You"}
	link := "http://" + *listen + review.Prefix + "t/demo"
	if *public {
		links, err := review.OpenLinks(filepath.Join(os.TempDir(), "review-poc-links.json"))
		if err != nil {
			log.Fatal(err)
		}
		_, token, err := links.Create("demo", "", "Reviewer", 24*time.Hour, 1)
		if err != nil {
			log.Fatal(err)
		}
		h = &review.Host{Mode: review.Public, Reviews: mem, Sessions: links}
		link = "http://" + *listen + review.Prefix + "r/" + token
	}
	if *shots != "" {
		if rv.IsSim() {
			h.Shots = pocShots{dir: *shots} // sim screenshots need no browser
		} else {
			browser := review.FindBrowser()
			if browser == "" {
				log.Fatal("--shots needs Chromium or Chrome")
			}
			h.Shots = pocShots{dir: *shots, r: review.NewRenderer(browser, mem)}
		}
	}
	fmt.Printf("review host for %s\nopen: %s\n", up, link)
	log.Fatal(http.ListenAndServe(*listen, h))
}

// pocShots saves each note's screenshot as DIR/NOTE.png.
type pocShots struct {
	dir string
	r   *review.Renderer
}

func (s pocShots) NoteAdded(f review.Feedback, cookies []*http.Cookie) {
	go func() {
		png, err := s.r.Render(context.Background(), f, cookies)
		if err != nil {
			log.Printf("screenshot of %s: %v", f.ID, err)
			return
		}
		p := filepath.Join(s.dir, f.ID+".png")
		if err := os.WriteFile(p, png, 0o644); err != nil {
			log.Print(err)
			return
		}
		fmt.Printf("screenshot of %s: %s\n", f.ID, p)
	}()
}

// NoteImage saves a sim note's screenshot (review.ImageShots).
func (s pocShots) NoteImage(f review.Feedback, png []byte, err error) {
	if err != nil {
		log.Printf("screenshot of %s: %v", f.ID, err)
		return
	}
	p := filepath.Join(s.dir, f.ID+".png")
	if err := os.WriteFile(p, png, 0o644); err != nil {
		log.Print(err)
		return
	}
	fmt.Printf("screenshot of %s: %s\n", f.ID, p)
}
