package sim

import (
	"bytes"
	"strings"
	"testing"
)

func e(role, label, value string, x, y float64) Element {
	return Element{Role: role, Label: label, Value: value, Frame: Rect{X: x, Y: y, W: 100, H: 40}, Depth: 1}
}

func TestAssignKeepsRefsAndDiffs(t *testing.T) {
	app := App{Bundle: "com.apple.Preferences", Name: "Settings"}
	first := Snapshot{App: app, Size: Size{W: 1206, H: 2622}, Elements: []Element{
		{Role: "group", Frame: Rect{W: 1206, H: 2622}}, // unlabeled: no ref
		e("heading", "Settings", "", 0, 0),
		e("searchfield", "Search", "", 0, 100),
		e("cell", "General", "", 0, 200),
		e("cell", "Wi-Fi", "On", 0, 300),
	}}
	st, d := Assign(nil, "U1", first)
	if !d.First || d.Text(app) != "" {
		t.Fatalf("first snapshot should have no diff: %+v", d)
	}
	if len(st.Elements) != 4 || st.Elements[0].Ref != "@e1" || st.Elements[3].Ref != "@e4" || st.Next != 5 {
		t.Fatalf("refs: %+v", st.Elements)
	}
	g, ok := st.Ref("@e3")
	if !ok || g.Label != "General" {
		t.Fatalf("@e3 = %+v", g)
	}
	if x, y := g.Frame.Center(); x != 50 || y != 220 {
		t.Fatalf("center %d,%d", x, y)
	}

	second := Snapshot{App: app, Size: first.Size, Elements: []Element{
		e("heading", "Settings", "", 0, 0),
		e("searchfield", "Search", "wifi", 0, 100), // value changed
		e("cell", "Wi-Fi", "Off", 0, 300),          // value changed
		e("cell", "About", "", 0, 400),             // new
	}}
	st2, d2 := Assign(&st, "U1", second)
	refs := map[string]string{}
	for _, el := range st2.Elements {
		refs[el.Label] = el.Ref
	}
	if refs["Settings"] != "@e1" || refs["Search"] != "@e2" || refs["Wi-Fi"] != "@e4" || refs["About"] != "@e5" {
		t.Fatalf("refs not kept: %v", refs)
	}
	if len(d2.Added) != 1 || len(d2.Removed) != 1 || d2.Removed[0].Ref != "@e3" || len(d2.Changed) != 2 {
		t.Fatalf("diff: %+v", d2)
	}
	text := d2.Text(app)
	for _, want := range []string{"1 new, 1 gone, 2 changed", `+ @e5 cell "About"`, `- @e3 cell "General"`, `~ @e2 searchfield "Search" value="wifi"`, `value was ""`} {
		if !strings.Contains(text, want) {
			t.Errorf("diff text lacks %q:\n%s", want, text)
		}
	}
	if _, ok := st2.Ref("@e3"); ok {
		t.Fatal("a gone ref should not resolve")
	}

	// General comes back: a new ref, never @e3 again.
	st3, _ := Assign(&st2, "U1", first)
	gen := ""
	for _, el := range st3.Elements {
		if el.Label == "General" {
			gen = el.Ref
		}
	}
	if gen == "@e3" || gen == "" {
		t.Fatalf("General came back as %q; refs must not be reused", gen)
	}

	// Another device starts over.
	_, d4 := Assign(&st3, "U2", first)
	if !d4.First {
		t.Fatal("another device's state shouldn't be diffed")
	}
}

func TestAssignDuplicatesMatchNearest(t *testing.T) {
	app := App{Bundle: "x"}
	st, _ := Assign(nil, "U", Snapshot{App: app, Elements: []Element{e("button", "Add", "", 0, 0), e("button", "Add", "", 0, 500)}})
	// The second one moved a little; the first is gone.
	st2, d := Assign(&st, "U", Snapshot{App: app, Elements: []Element{e("button", "Add", "", 0, 510)}})
	if st2.Elements[0].Ref != "@e2" || len(d.Removed) != 1 || d.Removed[0].Ref != "@e1" {
		t.Fatalf("got %+v, diff %+v", st2.Elements, d)
	}
}

func TestAppChangeAndText(t *testing.T) {
	st, _ := Assign(nil, "U", Snapshot{App: App{Bundle: "a", Name: "A"}, Size: Size{W: 10, H: 20}, Elements: []Element{e("button", "Go", "", 0, 0)}})
	st2, d := Assign(&st, "U", Snapshot{App: App{Bundle: "b", Name: "B"}, Elements: []Element{e("button", "Stop", "", 0, 0)}})
	if !d.AppChanged || !strings.Contains(d.Text(st2.App), "the app changed: B (b), was A (a)") {
		t.Fatalf("diff %+v", d)
	}
	off := false
	st.Elements[0].Enabled = &off
	txt := st.Text()
	if !strings.Contains(txt, "A (a), screen 10x20 px") || !strings.Contains(txt, `@e1 button "Go" disabled (at 0,0 100x40)`) {
		t.Fatalf("text:\n%s", txt)
	}
}

func TestElementAtPrefersDeepest(t *testing.T) {
	els := []Element{
		{Role: "group", Frame: Rect{W: 1000, H: 1000}, Depth: 0},
		{Role: "cell", Label: "Row", Frame: Rect{X: 0, Y: 100, W: 1000, H: 100}, Depth: 1},
		{Role: "switch", Label: "On", Frame: Rect{X: 800, Y: 120, W: 100, H: 60}, Depth: 2},
	}
	if got, _ := ElementAt(els, 850, 150); got.Label != "On" {
		t.Fatalf("got %+v", got)
	}
	if got, _ := ElementAt(els, 10, 150); got.Label != "Row" {
		t.Fatalf("got %+v", got)
	}
	if _, ok := ElementAt(els, 2000, 2000); ok {
		t.Fatal("outside everything")
	}
}

func TestFrameCodec(t *testing.T) {
	b := EncodeFrame(FrameJPEG, 0x0102030405060708, []byte("jpg"))
	if len(b) != 12 || b[0] != 1 || b[1] != 1 || b[8] != 8 {
		t.Fatalf("% x", b)
	}
	typ, ts, payload, err := ParseFrame(b)
	if err != nil || typ != FrameJPEG || ts != 0x0102030405060708 || !bytes.Equal(payload, []byte("jpg")) {
		t.Fatalf("%d %x %q %v", typ, ts, payload, err)
	}
	if _, _, _, err := ParseFrame([]byte{1, 2}); err == nil {
		t.Fatal("short frame should fail")
	}
}

func TestDeviceSizeEitherWay(t *testing.T) {
	var a, b Device
	if err := a.UnmarshalJSON([]byte(`{"udid":"x","size":{"w":3,"h":4},"scale":2}`)); err != nil || a.Size != (Size{3, 4}) || a.Scale != 2 {
		t.Fatalf("%+v %v", a, err)
	}
	if err := b.UnmarshalJSON([]byte(`{"udid":"y","w":5,"h":6}`)); err != nil || b.Size != (Size{5, 6}) || b.UDID != "y" {
		t.Fatalf("%+v %v", b, err)
	}
}
