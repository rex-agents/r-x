package review

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// shotApp is an app under review that records the cookies it was sent.
type shotApp struct {
	srv     *httptest.Server
	mu      sync.Mutex
	cookies []string
}

func newShotApp(t *testing.T) *shotApp {
	a := &shotApp{}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.cookies = append(a.cookies, r.Header.Get("Cookie"))
		a.mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body style="margin:0"><div style="height:2400px;background:#e0f2fe"></div>`+
			`<button id="buy" style="position:absolute;top:1200px;left:40px;width:200px;height:60px">Buy</button></body></html>`)
	}))
	t.Cleanup(a.srv.Close)
	return a
}

func TestRenderServesTheNotesPageWithItsMark(t *testing.T) {
	app := newShotApp(t)
	up, _ := url.Parse(app.srv.URL)
	mem := NewMemory()
	mem.Add(Review{ID: "rv1", AppPort: 5173}, up)
	r := NewRenderer("", mem)
	var got struct{ page, mark, feedback string }
	var vp Viewport
	r.capture = func(ctx context.Context, pageURL string, v Viewport, ua string) ([]byte, error) {
		vp = v
		c := client()
		// The browser opens the one-time URL and lands on the note's page.
		_, got.page, _ = do(t, c, "GET", pageURL, nil, "")
		base := pageURL[:strings.Index(pageURL, Prefix)]
		_, got.mark, _ = do(t, c, "GET", base+Prefix+"mark.js", nil, "")
		code, _, _ := do(t, c, "POST", base+Prefix+"feedback", map[string]string{"Content-Type": "application/json"}, `{"kind":"note","comment":"x"}`)
		got.feedback = http.StatusText(code)
		return []byte("PNG"), nil
	}
	note := Feedback{ID: "n-1", Review: "rv1", Kind: "pin", Comment: "Bigger please", URL: "https://review.example/shop?item=2",
		Viewport: Viewport{W: 390, H: 844, DPR: 3}, Element: &Element{Selector: "#buy"}, Scroll: &Point{Y: 900}}
	png, err := r.Render(context.Background(), note, []*http.Cookie{{Name: "cart", Value: "3"}})
	if err != nil || string(png) != "PNG" {
		t.Fatalf("render: %q %v", png, err)
	}
	if !strings.Contains(got.page, Prefix+"mark.js") || strings.Contains(got.page, "overlay.js") {
		t.Errorf("the page should carry mark.js, not the overlay: %s", got.page)
	}
	if !strings.Contains(got.mark, `window.__reviewNote = {"id":"n-1"`) || !strings.Contains(got.mark, "Bigger please") || !strings.Contains(got.mark, "__reviewMark") {
		t.Errorf("mark.js: %.200s", got.mark)
	}
	if got.feedback != "Forbidden" {
		t.Errorf("a render took a note: %s", got.feedback)
	}
	if vp != (Viewport{W: 390, H: 844, DPR: 2}) {
		t.Errorf("viewport %+v", vp)
	}
	app.mu.Lock()
	sent := strings.Join(app.cookies, "|")
	app.mu.Unlock()
	if !strings.Contains(sent, "cart=3") || strings.Contains(sent, "rx_review") {
		t.Errorf("the app got cookies %q", sent)
	}
	// The job is gone once rendered: its URL no longer works.
	if r.job("x") != nil || len(r.jobs) != 0 {
		t.Errorf("jobs left: %v", r.jobs)
	}
	code, _, _ := do(t, client(), "GET", r.base+Prefix+"shot/anything?next=/", nil, "")
	if code != http.StatusNotFound {
		t.Errorf("unknown shot: %d", code)
	}
	if code, _, _ := do(t, client(), "GET", r.base+"/", nil, ""); code != http.StatusUnauthorized {
		t.Errorf("render listener without a job: %d", code)
	}
}

func TestShotViewport(t *testing.T) {
	for _, c := range []struct{ in, want Viewport }{
		{Viewport{}, Viewport{W: 1280, H: 800, DPR: 1}},
		{Viewport{W: 390, H: 844, DPR: 3}, Viewport{W: 390, H: 844, DPR: 2}},
		{Viewport{W: 9000, H: 100, DPR: 0.5}, Viewport{W: 2560, H: 240, DPR: 1}},
	} {
		if got := shotViewport(c.in); got != c.want {
			t.Errorf("shotViewport(%+v) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

type shotsSpy struct {
	mu      sync.Mutex
	notes   []Feedback
	cookies [][]*http.Cookie
}

func (s *shotsSpy) NoteAdded(f Feedback, c []*http.Cookie) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notes, s.cookies = append(s.notes, f), append(s.cookies, c)
}

func TestNotesGoToShotsAndScreenshotsStayPrivate(t *testing.T) {
	f := newFixture(t, Local)
	spy := &shotsSpy{}
	f.host.Shots = spy
	c := client()
	do(t, c, "GET", f.srv.URL+Prefix+"t/rv1", nil, "")
	u, _ := url.Parse(f.srv.URL)
	c.Jar.SetCookies(u, []*http.Cookie{{Name: AppCookiePrefix("rv1") + "session", Value: "abc"}, {Name: "elsewhere", Value: "1"}})
	body := `{"kind":"pin","comment":"x","shot":"/forged.png","shot_note":"forged","scroll":{"x":0,"y":120},
		"element":{"selector":"#a","tag":"a","rect":{"x":0,"y":0,"w":1,"h":1},"components":["Buy","Card","List","Page","App","Root","Router","Provider","Extra"],"source":"src/Buy.tsx:4:2"}}`
	if code, out, _ := do(t, c, "POST", f.srv.URL+Prefix+"feedback", map[string]string{"Content-Type": "application/json"}, body); code != http.StatusCreated {
		t.Fatalf("note: %d %s", code, out)
	}
	if len(spy.notes) != 1 || spy.notes[0].Shot != "" || spy.notes[0].ShotNote != "" || spy.notes[0].Scroll == nil || spy.notes[0].Scroll.Y != 120 {
		t.Fatalf("shots got %+v", spy.notes)
	}
	if e := spy.notes[0].Element; len(e.Components) != maxComponents || e.Source != "src/Buy.tsx:4:2" {
		t.Errorf("react info %+v", e)
	}
	if len(spy.cookies[0]) != 1 || spy.cookies[0][0].Name != "session" {
		t.Errorf("app cookies %v", spy.cookies[0])
	}
	// The owner attaches a screenshot; reviewers don't see where it is.
	notes, _ := f.mem.Notes("rv1")
	f.mem.mu.Lock()
	f.mem.notes["rv1"][0].Shot = "/api/threads/t1/assets/001-shot.png"
	f.mem.mu.Unlock()
	_, list, _ := do(t, c, "GET", f.srv.URL+Prefix+"feedback", nil, "")
	if strings.Contains(list, "assets") || !strings.Contains(list, notes[0].ID) {
		t.Errorf("reviewers see %s", list)
	}
}

func TestBatchNumbersScreenshotsAndShowsReact(t *testing.T) {
	notes := []Feedback{
		{ID: "n1", Kind: "note", Comment: "a", Shot: "/s1.png"},
		{ID: "n2", Kind: "note", Comment: "b"},
		{ID: "n3", Kind: "pin", Comment: "c", Shot: "/s3.png", Element: &Element{Selector: "#buy", Tag: "button",
			Components: []string{"BuyButton", "ProductCard"}, Source: "src/Shop.jsx:12:7"}},
	}
	msg := Batch("", notes, "")
	for _, want := range []string{"Screenshot: image 1 of this message", "Screenshot: image 2 of this message",
		"React: <BuyButton> in <ProductCard>, source src/Shop.jsx:12:7\n"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	if strings.Count(msg, "Screenshot:") != 2 {
		t.Errorf("screenshots:\n%s", msg)
	}
	// React info sits inside the quoted page data.
	if i, j := strings.Index(msg, "React:"), strings.LastIndex(msg, dataEnd); i > j {
		t.Errorf("React info outside the page data:\n%s", msg)
	}
}

// TestRenderWithChromium renders a real page. It needs a browser and RUX_TEST_BROWSER=1, since
// it starts Chromium.
func TestRenderWithChromium(t *testing.T) {
	browser := FindBrowser()
	if os.Getenv("RUX_TEST_BROWSER") == "" || browser == "" {
		t.Skip("set RUX_TEST_BROWSER=1, with Chromium or Chrome installed")
	}
	app := newShotApp(t)
	up, _ := url.Parse(app.srv.URL)
	mem := NewMemory()
	mem.Add(Review{ID: "rv1"}, up)
	r := NewRenderer(browser, mem)
	start := time.Now()
	png, err := r.Render(context.Background(), Feedback{Review: "rv1", Kind: "pin", URL: "http://x/",
		Viewport: Viewport{W: 400, H: 600, DPR: 2}, Scroll: &Point{Y: 900}, Point: &Point{X: 100, Y: 1230},
		Element: &Element{Selector: "#buy", Rect: Rect{X: 40, Y: 1200, W: 200, H: 60}, Offset: Point{X: .3, Y: .5}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Fatalf("not a PNG: %.20q", png)
	}
	w, h := binary.BigEndian.Uint32(png[16:20]), binary.BigEndian.Uint32(png[20:24])
	if w != 800 || h != 1200 {
		t.Errorf("screenshot is %dx%d, want 800x1200", w, h)
	}
	if dir := os.Getenv("RUX_TEST_SHOT_DIR"); dir != "" {
		os.WriteFile(dir+"/render-test.png", png, 0o644)
	}
	t.Logf("rendered %d bytes in %v", len(png), time.Since(start))
}

// TestRenderedPageReachesNothingLocal renders a page that tries to load from another loopback
// port, as the authority's own web app would be. It needs RUX_TEST_BROWSER=1 like the above.
func TestRenderedPageReachesNothingLocal(t *testing.T) {
	browser := FindBrowser()
	if os.Getenv("RUX_TEST_BROWSER") == "" || browser == "" {
		t.Skip("set RUX_TEST_BROWSER=1, with Chromium or Chrome installed")
	}
	var mu sync.Mutex
	var hits []string
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.Path)
		mu.Unlock()
	}))
	defer local.Close()
	lu, _ := url.Parse(local.URL)
	_, port, _ := net.SplitHostPort(lu.Host)
	var pageHits int
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		pageHits++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body><img src="`+local.URL+`/img"><img src="http://localhost:`+port+`/img2">`+
			`<script>fetch("`+local.URL+`/fetch",{method:"POST",mode:"no-cors",body:"{}"}).catch(()=>{})</script>hello</body></html>`)
	}))
	defer app.Close()
	up, _ := url.Parse(app.URL)
	mem := NewMemory()
	mem.Add(Review{ID: "rv1"}, up)
	r := NewRenderer(browser, mem)
	if _, err := r.Render(context.Background(), Feedback{Review: "rv1", Kind: "note", URL: "http://x/", Viewport: Viewport{W: 400, H: 300}}, nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if pageHits == 0 {
		t.Fatal("the page itself wasn't loaded")
	}
	if len(hits) > 0 {
		t.Errorf("the rendered page reached another local port: %v", hits)
	}
}
