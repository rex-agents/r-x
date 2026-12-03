// Command signsum signs a release's checksums.txt, so self-update can check it against the
// public key compiled into rux, rox, rix and rox-rex (internal/selfupdate/releasekey.go).
//
//	go run ./tools/signsum keygen
//	    prints a new key pair: the public key, to commit as selfupdate.ReleaseKey, and the
//	    secret key, to store as the RELEASE_SIGNING_KEY repository secret. Nothing is saved.
//	go run ./tools/signsum sign FILE
//	    writes FILE.sig, signed with the secret key in $RELEASE_SIGNING_KEY. goreleaser runs
//	    this (the signs section of .goreleaser.yaml). Without the variable it writes nothing
//	    while selfupdate.ReleaseKey is empty, and fails once that's set.
//	go run ./tools/signsum verify FILE PUBLIC_KEY
//	    checks FILE.sig. minisign -Vm FILE -P PUBLIC_KEY checks it too.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/rex-agents/r-x/internal/minisign"
	"github.com/rex-agents/r-x/internal/selfupdate"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "signsum:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: signsum keygen | sign FILE | verify FILE PUBLIC_KEY")
	}
	switch args[0] {
	case "keygen":
		pub, sec, err := minisign.GenerateKey(nil)
		if err != nil {
			return err
		}
		fmt.Printf("Public key (commit it as ReleaseKey in internal/selfupdate/releasekey.go):\n\n  %s\n\n", pub)
		fmt.Printf("Secret key (store it as the RELEASE_SIGNING_KEY repository secret; keep no other copy you don't need):\n\n  %s\n", sec)
		return nil
	case "sign":
		if len(args) != 2 {
			return fmt.Errorf("usage: signsum sign FILE")
		}
		raw := os.Getenv("RELEASE_SIGNING_KEY")
		if raw == "" {
			if selfupdate.ReleaseKey != "" {
				return fmt.Errorf("RELEASE_SIGNING_KEY isn't set, and the binaries refuse a release whose checksums.txt isn't signed")
			}
			fmt.Fprintf(os.Stderr, "signsum: RELEASE_SIGNING_KEY isn't set and there's no release public key yet, so %s isn't signed\n", args[1])
			return nil
		}
		key, err := minisign.ParseSecretKey(raw)
		if err != nil {
			return err
		}
		if selfupdate.ReleaseKey != "" {
			if pub, err := minisign.ParsePublicKey(selfupdate.ReleaseKey); err != nil || pub.String() != key.Public().String() {
				return fmt.Errorf("RELEASE_SIGNING_KEY isn't the secret half of selfupdate.ReleaseKey")
			}
		}
		msg, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		comment := fmt.Sprintf("timestamp:%d\tfile:%s", time.Now().Unix(), filepath.Base(args[1]))
		sig, err := minisign.Sign(key, msg, comment)
		if err != nil {
			return err
		}
		return os.WriteFile(args[1]+".sig", []byte(sig), 0o644)
	case "verify":
		if len(args) != 3 {
			return fmt.Errorf("usage: signsum verify FILE PUBLIC_KEY")
		}
		pub, err := minisign.ParsePublicKey(args[2])
		if err != nil {
			return err
		}
		msg, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		sig, err := os.ReadFile(args[1] + ".sig")
		if err != nil {
			return err
		}
		comment, err := minisign.Verify(pub, msg, sig)
		if err != nil {
			return err
		}
		fmt.Printf("Signature and comment signature verified\nTrusted comment: %s\n", comment)
		return nil
	}
	return fmt.Errorf("unknown command %q", args[0])
}
