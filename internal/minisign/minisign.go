// Package minisign signs and verifies files with Ed25519 in minisign's formats, so a
// signature it makes can also be checked by hand with minisign:
//
//	minisign -Vm checksums.txt -P <public key>
//
// It makes and reads minisign's "Ed" signatures (the message itself is signed, not a
// BLAKE2b prehash), with the trusted comment covered by the global signature. Secret keys
// use this package's own one-line format, not minisign's encrypted key file: they're meant
// for a CI secret.
package minisign

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

var alg = [2]byte{'E', 'd'}

// PublicKey is a minisign public key: an Ed25519 key and the 8-byte ID signatures name.
type PublicKey struct {
	ID  [8]byte
	Key ed25519.PublicKey
}

// SecretKey is a signing key and its ID.
type SecretKey struct {
	ID  [8]byte
	Key ed25519.PrivateKey
}

// IDString is the key ID as minisign prints it.
func IDString(id [8]byte) string { return fmt.Sprintf("%016X", binary.LittleEndian.Uint64(id[:])) }

// GenerateKey makes a new key pair from r (crypto/rand when nil).
func GenerateKey(r io.Reader) (PublicKey, SecretKey, error) {
	if r == nil {
		r = rand.Reader
	}
	pub, priv, err := ed25519.GenerateKey(r)
	if err != nil {
		return PublicKey{}, SecretKey{}, err
	}
	var id [8]byte
	if _, err := io.ReadFull(r, id[:]); err != nil {
		return PublicKey{}, SecretKey{}, err
	}
	return PublicKey{ID: id, Key: pub}, SecretKey{ID: id, Key: priv}, nil
}

// String is the public key's base64 line, the form minisign -P takes.
func (p PublicKey) String() string {
	b := append(append(alg[:], p.ID[:]...), p.Key...)
	return base64.StdEncoding.EncodeToString(b)
}

// File is the public key in minisign's .pub file format.
func (p PublicKey) File() string {
	return "untrusted comment: minisign public key " + IDString(p.ID) + "\n" + p.String() + "\n"
}

// String is the secret key's one-line form: base64 of "Ed", the key ID and the Ed25519 seed.
func (s SecretKey) String() string {
	b := append(append(alg[:], s.ID[:]...), s.Key.Seed()...)
	return base64.StdEncoding.EncodeToString(b)
}

// Public is the secret key's public half.
func (s SecretKey) Public() PublicKey {
	return PublicKey{ID: s.ID, Key: s.Key.Public().(ed25519.PublicKey)}
}

// ParsePublicKey reads a public key: its base64 line, or a whole .pub file.
func ParsePublicKey(s string) (PublicKey, error) {
	line := lastLine(s)
	b, err := base64.StdEncoding.DecodeString(line)
	if err != nil || len(b) != 2+8+ed25519.PublicKeySize || b[0] != alg[0] || b[1] != alg[1] {
		return PublicKey{}, errors.New("not a minisign Ed25519 public key")
	}
	var p PublicKey
	copy(p.ID[:], b[2:10])
	p.Key = ed25519.PublicKey(bytes.Clone(b[10:]))
	return p, nil
}

// ParseSecretKey reads a secret key in SecretKey.String's form.
func ParseSecretKey(s string) (SecretKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != 2+8+ed25519.SeedSize || b[0] != alg[0] || b[1] != alg[1] {
		return SecretKey{}, errors.New("not a signing key from signsum keygen")
	}
	var k SecretKey
	copy(k.ID[:], b[2:10])
	k.Key = ed25519.NewKeyFromSeed(b[10:])
	return k, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// Sign signs msg, returning a minisign signature file with trustedComment (one line).
func Sign(k SecretKey, msg []byte, trustedComment string) (string, error) {
	if strings.ContainsAny(trustedComment, "\r\n") {
		return "", errors.New("the trusted comment must be one line")
	}
	sig := ed25519.Sign(k.Key, msg)
	global := ed25519.Sign(k.Key, append(bytes.Clone(sig), trustedComment...))
	line := append(append(alg[:], k.ID[:]...), sig...)
	return "untrusted comment: signature from signsum secret key\n" +
		base64.StdEncoding.EncodeToString(line) + "\n" +
		"trusted comment: " + trustedComment + "\n" +
		base64.StdEncoding.EncodeToString(global) + "\n", nil
}

// Verify checks a minisign signature file over msg with p, and returns its trusted comment.
// Both the signature and the global signature over the trusted comment must be valid, and
// the signature must name p's key ID.
func Verify(p PublicKey, msg []byte, sigFile []byte) (string, error) {
	lines := strings.Split(strings.ReplaceAll(string(sigFile), "\r\n", "\n"), "\n")
	if len(lines) < 4 || !strings.HasPrefix(lines[0], "untrusted comment:") || !strings.HasPrefix(lines[2], "trusted comment: ") {
		return "", errors.New("not a minisign signature")
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[1]))
	if err != nil || len(b) != 2+8+ed25519.SignatureSize {
		return "", errors.New("not a minisign signature")
	}
	if b[0] != alg[0] || b[1] != alg[1] {
		return "", errors.New("the signature isn't a minisign Ed signature (sign without prehashing)")
	}
	if !bytes.Equal(b[2:10], p.ID[:]) {
		return "", fmt.Errorf("the signature is from key %s, not %s", IDString([8]byte(b[2:10])), IDString(p.ID))
	}
	sig := b[10:]
	if !ed25519.Verify(p.Key, msg, sig) {
		return "", errors.New("the signature doesn't match")
	}
	comment := strings.TrimPrefix(lines[2], "trusted comment: ")
	global, err := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[3]))
	if err != nil || len(global) != ed25519.SignatureSize || !ed25519.Verify(p.Key, append(bytes.Clone(sig), comment...), global) {
		return "", errors.New("the signature's trusted comment doesn't match")
	}
	return comment, nil
}
