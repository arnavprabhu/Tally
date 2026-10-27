package release

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func TestSignVerifyRoundTrip(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	keys := []string{base64.StdEncoding.EncodeToString(pub)}
	h := strings.Repeat("ab", 32)
	m, err := Format("1.2.3", map[string]string{"linux_amd64": h, "darwin_arm64": h})
	if err != nil {
		t.Fatal(err)
	}
	sig := Sign(priv, m)
	got, err := verifyWith(keys, m, []byte(sig))
	if err != nil || got.Version != "1.2.3" || got.Binaries["darwin_arm64"] != h || len(got.Binaries) != 2 {
		t.Fatalf("verify: %+v %v", got, err)
	}
	if _, err := got.Binary("windows", "amd64"); err == nil {
		t.Fatal("missing platform accepted")
	}

	// Any change to the manifest breaks the signature.
	tampered := []byte(strings.Replace(string(m), "1.2.3", "9.9.9", 1))
	if _, err := verifyWith(keys, tampered, []byte(sig)); err == nil {
		t.Fatal("tampered manifest accepted")
	}
	// A different key is rejected.
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := verifyWith(keys, m, []byte(Sign(other, m))); err == nil {
		t.Fatal("foreign key accepted")
	}
	if _, err := verifyWith(keys, m, []byte("not base64")); err == nil {
		t.Fatal("garbage signature accepted")
	}
	// The real trusted keys are well-formed.
	for _, k := range PublicKeys {
		if b, err := base64.StdEncoding.DecodeString(k); err != nil || len(b) != ed25519.PublicKeySize {
			t.Fatalf("bad trusted key %q", k)
		}
	}
}

func TestParseRejectsJunk(t *testing.T) {
	for _, s := range []string{
		"",
		"version 1.2.3\n",
		Magic + "\nversion 1.2.3\n",
		Magic + "\nversion 1.2.3\nsha256 linux_amd64 xyz\n",
		Magic + "\nversion 1.2.3\nrun sh -c evil\n",
	} {
		if _, err := parse([]byte(s)); err == nil {
			t.Fatalf("accepted %q", s)
		}
	}
}
