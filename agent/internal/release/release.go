// Package release defines the signed release manifest the self-updater trusts.
//
// A release is published as two files next to the tarballs:
//
//	/downloads/release.txt      the manifest (version + sha256 of each platform's binary)
//	/downloads/release.txt.sig  base64 ed25519 signature over the exact manifest bytes
//
// The signing key never touches the server or the build: releases are signed on the
// maintainer's machine (scripts/sign-release.sh) and the public half is compiled into
// the agent (PublicKeys). The server only serves bytes, so a compromised deployment,
// DNS record or network path cannot make an installed agent run new code — it can at
// most withhold updates.
package release

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Magic is the first line of every manifest.
const Magic = "tally-release v1"

// PublicKeys are the base64 ed25519 keys release manifests may be signed with. More
// than one allows key rotation: ship the new key in a release signed by the old one.
var PublicKeys = []string{
	"QHsUzRuQTjns7fMgR7OP50pdkaf4ofl4afT0tg1axP8=",
}

var (
	versionRE  = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	platformRE = regexp.MustCompile(`^[a-z0-9]+_[a-z0-9]+$`)
	sha256RE   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Manifest is a parsed, verified release manifest.
type Manifest struct {
	Version string
	// Binaries maps "os_arch" (e.g. darwin_arm64) to the lowercase hex sha256 of the
	// tally binary inside tally_<os>_<arch>.tar.gz.
	Binaries map[string]string
}

// Format renders a manifest in its canonical form (the bytes that get signed).
func Format(version string, binaries map[string]string) ([]byte, error) {
	if !versionRE.MatchString(version) {
		return nil, fmt.Errorf("bad version %q", version)
	}
	if len(binaries) == 0 {
		return nil, errors.New("no binaries")
	}
	keys := make([]string, 0, len(binaries))
	for k := range binaries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b bytes.Buffer
	b.WriteString(Magic + "\n")
	b.WriteString("version " + version + "\n")
	for _, k := range keys {
		if !platformRE.MatchString(k) || !sha256RE.MatchString(binaries[k]) {
			return nil, fmt.Errorf("bad entry %q %q", k, binaries[k])
		}
		b.WriteString("sha256 " + k + " " + binaries[k] + "\n")
	}
	return b.Bytes(), nil
}

// Sign returns the base64 signature line for a manifest.
func Sign(priv ed25519.PrivateKey, manifest []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, manifest)) + "\n"
}

// Verify checks sig against the trusted keys and parses the manifest. Nothing in the
// manifest is looked at before the signature checks out.
func Verify(manifest, sig []byte) (*Manifest, error) {
	return verifyWith(PublicKeys, manifest, sig)
}

func verifyWith(keys []string, manifest, sig []byte) (*Manifest, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || len(raw) != ed25519.SignatureSize {
		return nil, errors.New("release signature is malformed")
	}
	ok := false
	for _, k := range keys {
		pub, err := base64.StdEncoding.DecodeString(k)
		if err != nil || len(pub) != ed25519.PublicKeySize {
			continue
		}
		if ed25519.Verify(ed25519.PublicKey(pub), manifest, raw) {
			ok = true
			break
		}
	}
	if !ok {
		return nil, errors.New("release signature does not match any trusted key")
	}
	return parse(manifest)
}

func parse(manifest []byte) (*Manifest, error) {
	m := &Manifest{Binaries: map[string]string{}}
	sc := bufio.NewScanner(bytes.NewReader(manifest))
	line := 0
	for sc.Scan() {
		line++
		f := strings.Fields(sc.Text())
		switch {
		case line == 1:
			if sc.Text() != Magic {
				return nil, errors.New("not a tally release manifest")
			}
		case len(f) == 2 && f[0] == "version" && versionRE.MatchString(f[1]) && m.Version == "":
			m.Version = f[1]
		case len(f) == 3 && f[0] == "sha256" && platformRE.MatchString(f[1]) && sha256RE.MatchString(f[2]):
			m.Binaries[f[1]] = f[2]
		case len(f) == 0:
		default:
			return nil, fmt.Errorf("release manifest line %d is malformed", line)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if m.Version == "" || len(m.Binaries) == 0 {
		return nil, errors.New("release manifest is incomplete")
	}
	return m, nil
}

// Binary returns the expected sha256 for a platform.
func (m *Manifest) Binary(goos, goarch string) ([]byte, error) {
	h, ok := m.Binaries[goos+"_"+goarch]
	if !ok {
		return nil, fmt.Errorf("release %s has no build for %s/%s", m.Version, goos, goarch)
	}
	return hex.DecodeString(h)
}
