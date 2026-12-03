package minisign

import (
	"strings"
	"testing"
)

func TestSignVerifyRoundTrip(t *testing.T) {
	pub, sec, err := GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte("abc  r-x_1.0.0_linux_amd64.tar.gz\n")
	sig, err := Sign(sec, msg, "file:checksums.txt")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePublicKey(pub.File())
	if err != nil {
		t.Fatal(err)
	}
	if c, err := Verify(p, msg, []byte(sig)); err != nil || c != "file:checksums.txt" {
		t.Fatalf("Verify = %q, %v", c, err)
	}
	s2, err := ParseSecretKey(sec.String())
	if err != nil || s2.Public().String() != pub.String() {
		t.Fatalf("secret key round trip: %v", err)
	}
}

func TestVerifyRefusesChanges(t *testing.T) {
	pub, sec, _ := GenerateKey(nil)
	other, _, _ := GenerateKey(nil)
	msg := []byte("hello\n")
	sig, _ := Sign(sec, msg, "c")
	lines := strings.Split(sig, "\n")
	for name, tc := range map[string]struct {
		key PublicKey
		msg []byte
		sig string
	}{
		"changed message":    {pub, []byte("hellO\n"), sig},
		"other key":          {other, msg, sig},
		"changed comment":    {pub, msg, strings.Join(append(append([]string{}, lines[:2]...), "trusted comment: d", lines[3], ""), "\n")},
		"empty":              {pub, msg, ""},
		"garbage":            {pub, msg, "untrusted comment: x\nnot base64\ntrusted comment: c\nx\n"},
		"other key, same ID": {PublicKey{ID: pub.ID, Key: other.Key}, msg, sig},
	} {
		if _, err := Verify(tc.key, tc.msg, []byte(tc.sig)); err == nil {
			t.Errorf("%s: verified", name)
		}
	}
}
