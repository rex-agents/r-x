package roxsimd

import (
	"archive/tar"
	"bytes"
	"io"
	"testing"
)

func TestTarHasTheSources(t *testing.T) {
	data, err := Tar()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Size == 0 {
			t.Errorf("%s is empty", h.Name)
		}
		got[h.Name] = true
	}
	for _, want := range []string{"Sources/main.swift", "Sources/Service.swift", "bridge/SimBridge.h", "bridge/SimBridge.m"} {
		if !got[want] {
			t.Errorf("tar lacks %s; has %v", want, got)
		}
	}
	for name := range got {
		if name == "Tests/main.swift" {
			t.Errorf("tar has the tests, which would clash with Sources/main.swift")
		}
	}
}
