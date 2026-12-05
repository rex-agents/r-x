package rux

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// The home-screen icon is icon.svg's prompt in the theme's accent on its background: no mascot.
func TestIconIsThePromptInTheAccent(t *testing.T) {
	bg, fg := color.NRGBA{0x1a, 0x15, 0x12, 255}, color.NRGBA{0xf0, 0x96, 0x5f, 255}
	for _, maskable := range []bool{false, true} {
		img := renderIcon(512, maskable, "#1a1512", "#f0965f")
		at := img.NRGBAAt
		if at(4, 4) != bg || at(507, 507) != bg || at(256, 140) != bg {
			t.Errorf("maskable=%v: background %v %v %v", maskable, at(4, 4), at(507, 507), at(256, 140))
		}
		if got := at(310, 320); got != fg { // the underscore's middle
			t.Errorf("maskable=%v: underscore %v, want the accent", maskable, got)
		}
		for i := 3; i < len(img.Pix); i += 4 {
			if img.Pix[i] != 255 {
				t.Fatalf("maskable=%v: not opaque", maskable)
			}
		}
	}
	// The maskable one draws the prompt smaller, inside the part launchers never crop.
	full, mask := renderIcon(512, false, "#000000", "#ffffff"), renderIcon(512, true, "#000000", "#ffffff")
	if full.NRGBAAt(140, 175).R < 200 || mask.NRGBAAt(140, 175).R > 50 {
		t.Errorf("the chevron's top: full %v, maskable %v", full.NRGBAAt(140, 175), mask.NRGBAAt(140, 175))
	}
	if dir := os.Getenv("RUX_ICON_OUT"); dir != "" { // to look at them
		for name, img := range map[string]*image.NRGBA{"icon-512.png": renderIcon(512, false, "#1a1512", "#f0965f"),
			"maskable-512.png": renderIcon(512, true, "#1a1512", "#f0965f"), "apple-touch-icon-light.png": renderIcon(180, false, "#f6f1ea", "#2f6fdd")} {
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			png.Encode(f, img)
			f.Close()
		}
	}
}
