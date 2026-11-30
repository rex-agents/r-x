// Package roxsimd carries rox-simd's Swift and Objective-C sources, so rox template macos --xcode can
// build the helper inside the Xcode guest it prepares. The sources build with Xcode alone; see the
// Makefile's rox-simd target and internal/rox's templateSimdScript, which build them the same way.
package roxsimd

import (
	"archive/tar"
	"bytes"
	"embed"
	"io/fs"
	"sort"
)

//go:embed Sources/*.swift bridge/SimBridge.h bridge/SimBridge.m
var source embed.FS

// Tar is the sources as an uncompressed tar: Sources/*.swift and bridge/SimBridge.{h,m}.
func Tar() ([]byte, error) {
	var names []string
	if err := fs.WalkDir(source, ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			names = append(names, path)
		}
		return err
	}); err != nil {
		return nil, err
	}
	sort.Strings(names)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, name := range names {
		data, err := source.ReadFile(name)
		if err != nil {
			return nil, err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
