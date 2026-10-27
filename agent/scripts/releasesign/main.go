// Command releasesign creates, signs and checks tally release manifests
// (see internal/release). The private key stays on the maintainer's machine.
//
//	go run ./scripts/releasesign keygen  -key ~/.config/tally-release/signing.key
//	go run ./scripts/releasesign manifest -version 1.2.3 -dir WORK -out release.txt
//	go run ./scripts/releasesign sign    -key KEY -in release.txt -out release.txt.sig
//	go run ./scripts/releasesign verify  -in release.txt -sig release.txt.sig [-match built.txt]
//
// manifest expects WORK/<os>_<arch>/tally for every platform.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/release"
)

func main() {
	if len(os.Args) < 2 {
		fail(errors.New("usage: releasesign keygen|manifest|sign|verify [flags]"))
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	key := fs.String("key", "", "private key file")
	in := fs.String("in", "", "manifest file")
	out := fs.String("out", "", "output file")
	sig := fs.String("sig", "", "signature file")
	version := fs.String("version", "", "release version")
	dir := fs.String("dir", "", "build dir with <os>_<arch>/tally")
	match := fs.String("match", "", "verify: also require the manifest to equal this file byte for byte")
	_ = fs.Parse(os.Args[2:])

	var err error
	switch os.Args[1] {
	case "keygen":
		err = keygen(*key)
	case "manifest":
		err = manifest(*version, *dir, *out)
	case "sign":
		err = sign(*key, *in, *out)
	case "verify":
		err = verify(*in, *sig, *match)
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "releasesign:", err)
	os.Exit(1)
}

func keygen(path string) error {
	if path == "" {
		return errors.New("-key is required")
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists; refusing to overwrite a signing key", path)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(priv.Seed())+"\n"), 0o600); err != nil {
		return err
	}
	fmt.Println(base64.StdEncoding.EncodeToString(pub))
	return nil
}

func loadKey(path string) (ed25519.PrivateKey, error) {
	if path == "" {
		return nil, errors.New("-key is required")
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s is readable by others (chmod 600 it)", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("%s is not a releasesign key", path)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func manifest(version, dir, out string) error {
	if dir == "" || out == "" {
		return errors.New("-dir and -out are required")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	bins := map[string]string{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name(), "tally"))
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		bins[e.Name()] = hex.EncodeToString(h.Sum(nil))
	}
	m, err := release.Format(version, bins)
	if err != nil {
		return err
	}
	return os.WriteFile(out, m, 0o644)
}

func sign(keyPath, in, out string) error {
	priv, err := loadKey(keyPath)
	if err != nil {
		return err
	}
	m, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	s := release.Sign(priv, m)
	// Refuse to write a signature the shipped agent would reject (wrong key).
	if _, err := release.Verify(m, []byte(s)); err != nil {
		return fmt.Errorf("signed, but the agent would not accept it: %w (is %s the key in internal/release.PublicKeys?)", err, keyPath)
	}
	return os.WriteFile(out, []byte(s), 0o644)
}

func verify(in, sigPath, match string) error {
	m, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	if match != "" {
		built, err := os.ReadFile(match)
		if err != nil {
			return err
		}
		if !bytes.Equal(m, built) {
			return fmt.Errorf("%s does not match the signed %s", match, in)
		}
	}
	s, err := os.ReadFile(sigPath)
	if err != nil {
		return err
	}
	man, err := release.Verify(m, s)
	if err != nil {
		return err
	}
	fmt.Printf("ok: tally %s (%d platforms)\n", man.Version, len(man.Binaries))
	return nil
}
