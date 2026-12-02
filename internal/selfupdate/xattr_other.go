//go:build !darwin && !linux

package selfupdate

func clearXattrs(string) error { return nil }
