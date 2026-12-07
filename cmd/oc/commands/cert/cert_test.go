package cert

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func load(t *testing.T, p string) *x509.Certificate {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	blk, _ := pem.Decode(b)
	c, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// What a phone does with it: trust the authority alone, and check the
// server's certificate against it for the address it was opened at.
func TestSignedByOwnCA(t *testing.T) {
	dir := t.TempDir()
	crt, key := filepath.Join(dir, "server.crt"), filepath.Join(dir, "server.key")
	caCrt, caKey := caPaths(crt)
	if err := writeCA(caCrt, caKey, 3650); err != nil {
		t.Fatal(err)
	}
	hosts := []string{"localhost", "127.0.0.1", "192.168.1.20", "box.lan"}
	if _, err := writeSigned(crt, key, caCrt, caKey, hosts, 820); err != nil {
		t.Fatal(err)
	}
	ca, leaf := load(t, caCrt), load(t, crt)
	if !ca.IsCA || leaf.IsCA {
		t.Fatalf("authority IsCA %v, server IsCA %v", ca.IsCA, leaf.IsCA)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	for _, h := range []string{"192.168.1.20", "box.lan", "localhost"} {
		if _, err := leaf.Verify(x509.VerifyOptions{DNSName: h, Roots: roots, CurrentTime: time.Now()}); err != nil {
			t.Errorf("%s: %v", h, err)
		}
	}
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: "10.0.0.9", Roots: roots}); err == nil {
		t.Error("verified for an address it was not made for")
	}
	if st, _ := os.Stat(caKey); st.Mode().Perm() != 0o600 {
		t.Errorf("authority key mode %v", st.Mode().Perm())
	}

	// A new certificate for a new address is trusted by the same authority.
	if _, err := writeSigned(crt, key, caCrt, caKey, []string{"10.8.0.1"}, 820); err != nil {
		t.Fatal(err)
	}
	if _, err := load(t, crt).Verify(x509.VerifyOptions{DNSName: "10.8.0.1", Roots: roots}); err != nil {
		t.Errorf("re-signed: %v", err)
	}
}
