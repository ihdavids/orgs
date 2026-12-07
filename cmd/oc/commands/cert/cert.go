package cert

// `orgs cert` makes a self-signed certificate for a server on this machine, so
// it can serve https (and, with httpsOnly, nothing else) without anybody
// knowing what openssl is. It writes the files the config's servercrt and
// serverkey name, for localhost, 127.0.0.1 and ::1 plus any -host given.
//
// It leaves a pair that is already there alone unless told -force, and says
// when that one runs out, so asking is safe and is how a client finds out
// whether it is time for a new one.
//
// 820 days, not ten years: macOS refuses a TLS certificate valid for more
// than 825 days, and somebody who adds this one to their keychain to quiet
// the browser's warning should not then be told it is invalid.
//
// -ca makes it the way a phone wants it (the phone app over your own VPN, see
// docs/mobile.org): a small certificate authority of its own, orgs-ca.crt
// beside the certificate, which the phone is told to trust once, and the
// server's certificate signed by it. The authority is made once and kept, so
// a new certificate - the server got a new address, the old one ran out - is
// trusted by a phone that already trusts the authority. The server hands the
// authority out at /mobile/ca.crt (never its key).

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"flag"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ihdavids/orgs/cmd/oc/commands"
	"github.com/ihdavids/orgs/internal/common"
)

type Cert struct {
	Crt   string
	Key   string
	Hosts string
	Days  int
	Force bool
	CA    bool
	NewCA bool
}

// Answer is the -json shape.
type Answer struct {
	Crt     string    `json:"crt"`
	Key     string    `json:"key"`
	Expires time.Time `json:"expires"`
	Made    bool      `json:"made"` // false: the pair was already there and was left alone
	// With -ca: the authority to trust on the phone, and whether it is new.
	CA    string `json:"ca,omitempty"`
	NewCA bool   `json:"newCa,omitempty"`
}

func (self *Cert) Unmarshal(unmarshal func(interface{}) error) error { return unmarshal(self) }
func (self *Cert) StartPlugin(manager *common.PluginManager)         {}
func (self *Cert) NeedsNoServer() bool                               { return true }
func (self *Cert) HelpGroup() string                                 { return "The server" }

func (self *Cert) SetupParameters(fset *flag.FlagSet) {
	fset.StringVar(&self.Crt, "crt", "", "where to write the certificate (default: servercrt in the config)")
	fset.StringVar(&self.Key, "key", "", "where to write its private key (default: serverkey in the config)")
	fset.StringVar(&self.Hosts, "host", "", "more names or addresses it is for, comma separated (always localhost, 127.0.0.1, ::1)")
	fset.IntVar(&self.Days, "days", 820, "how long it is good for")
	fset.BoolVar(&self.Force, "force", false, "replace a certificate that is already there")
	fset.BoolVar(&self.CA, "ca", false, "sign it with a certificate authority of its own (orgs-ca.crt beside it), for a phone to trust once")
	fset.BoolVar(&self.NewCA, "new-ca", false, "with -ca: make a new authority even if there is one (every phone must trust the new one)")
}

// caPaths are the authority's files, beside the certificate. The server finds
// orgs-ca.crt the same way (mobileCAPath).
func caPaths(crt string) (string, string) {
	dir := filepath.Dir(crt)
	return filepath.Join(dir, "orgs-ca.crt"), filepath.Join(dir, "orgs-ca.key")
}

func (self *Cert) Exec(core *commands.Core) {
	crt, key := self.Crt, self.Key
	if s := core.ServerSettings; s != nil {
		if crt == "" {
			crt = s.ServerCrt
		}
		if key == "" {
			key = s.ServerKey
		}
	}
	if crt == "" || key == "" {
		commands.Fail("cert: nowhere to write it - set servercrt and serverkey under server: in the config, or pass -crt and -key")
		os.Exit(1)
	}
	if !self.Force {
		if expires, err := expiry(crt); err == nil {
			if _, err := os.Stat(key); err == nil {
				commands.RenderOne(Answer{Crt: crt, Key: key, Expires: expires}, func() {
					fmt.Printf("%s is already there (good until %s); -force to replace it\n", crt, expires.Local().Format("2006-01-02"))
				})
				return
			}
		}
	}
	if self.CA {
		self.withCA(crt, key)
		return
	}
	expires, err := write(crt, key, self.hosts(), self.Days)
	if err != nil {
		commands.Fail("cert: %v", err)
		os.Exit(1)
	}
	commands.RenderOne(Answer{Crt: crt, Key: key, Expires: expires, Made: true}, func() {
		fmt.Printf("Wrote %s and %s, good until %s.\n", crt, key, expires.Local().Format("2006-01-02"))
		fmt.Printf("Serve it with  allowHttps: true  (and httpsOnly: true for nothing but https), then restart.\n")
	})
}

func (self *Cert) withCA(crt, key string) {
	caCrt, caKey := caPaths(crt)
	made := false
	if _, err := os.Stat(caCrt); err != nil || self.NewCA {
		if err := writeCA(caCrt, caKey, 3650); err != nil {
			commands.Fail("cert: %v", err)
			os.Exit(1)
		}
		made = true
	}
	expires, err := writeSigned(crt, key, caCrt, caKey, self.hosts(), self.Days)
	if err != nil {
		commands.Fail("cert: %v", err)
		os.Exit(1)
	}
	commands.RenderOne(Answer{Crt: crt, Key: key, Expires: expires, Made: true, CA: caCrt, NewCA: made}, func() {
		if made {
			fmt.Printf("Made a certificate authority: %s (its key %s stays on this machine).\n", caCrt, caKey)
		} else {
			fmt.Printf("Signed with the authority already there: %s.\n", caCrt)
		}
		fmt.Printf("Wrote %s and %s for %s, good until %s.\n", crt, key, strings.Join(self.hosts(), ", "),
			expires.Local().Format("2006-01-02"))
		fmt.Printf("Serve it with  allowHttps: true, then restart the server.\n")
		if made {
			fmt.Printf("\nOn the phone, trust %s once: open http://<this machine>:<port>/mobile/ca.crt\n"+
				"to download it, then Settings > Security > Encryption & credentials > Install a certificate >\n"+
				"CA certificate. (orgs help pair has the whole of it.)\n", filepath.Base(caCrt))
		}
	})
}

func (self *Cert) hosts() []string {
	hosts := []string{"localhost", "127.0.0.1", "::1"}
	for _, h := range strings.Split(self.Hosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

func expiry(crt string) (time.Time, error) {
	data, err := os.ReadFile(crt)
	if err != nil {
		return time.Time{}, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return time.Time{}, fmt.Errorf("%s is not a PEM certificate", crt)
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return time.Time{}, err
	}
	return c.NotAfter, nil
}

func write(crt, key string, hosts []string, days int) (time.Time, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return time.Time{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return time.Time{}, err
	}
	now := time.Now()
	tmpl := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "orgs on " + hostname(), Organization: []string{"orgs (self-signed)"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Duration(days) * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		// Its own issuer, so it can be trusted as itself: a client pins it as
		// the one CA it believes for this server.
		IsCA: true,
	}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return time.Time{}, err
	}
	keyDer, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return time.Time{}, err
	}
	for _, p := range []string{crt, key} {
		if dir := filepath.Dir(p); dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return time.Time{}, err
			}
		}
	}
	// The key first, readable by its owner only; a certificate with no key
	// beside it is the worse half-written state.
	if err := os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDer}), 0o600); err != nil {
		return time.Time{}, err
	}
	if err := os.WriteFile(crt, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return time.Time{}, err
	}
	return tmpl.NotAfter, nil
}

// writeCA makes the authority: a certificate that may sign others and
// nothing else, and its key (0600).
func writeCA(crt, key string, days int) error {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	now := time.Now()
	tmpl := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "orgs CA on " + hostname(), Organization: []string{"orgs (your own)"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Duration(days) * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		// It signs server certificates and no further authorities.
		MaxPathLenZero: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return err
	}
	return writePair(crt, key, der, priv)
}

// writeSigned makes the server's certificate for hosts, signed by the
// authority in caCrt/caKey.
func writeSigned(crt, key, caCrt, caKey string, hosts []string, days int) (time.Time, error) {
	ca, caPriv, err := readCA(caCrt, caKey)
	if err != nil {
		return time.Time{}, err
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return time.Time{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return time.Time{}, err
	}
	now := time.Now()
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "orgs on " + hostname(), Organization: []string{"orgs"}},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Duration(days) * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if tmpl.NotAfter.After(ca.NotAfter) {
		tmpl.NotAfter = ca.NotAfter
	}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, ca, &priv.PublicKey, caPriv)
	if err != nil {
		return time.Time{}, err
	}
	return tmpl.NotAfter, writePair(crt, key, der, priv)
}

func readCA(crt, key string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	cb, err := os.ReadFile(crt)
	if err != nil {
		return nil, nil, err
	}
	kb, err := os.ReadFile(key)
	if err != nil {
		return nil, nil, fmt.Errorf("the authority's key: %w (-new-ca makes a new authority)", err)
	}
	cp, _ := pem.Decode(cb)
	kp, _ := pem.Decode(kb)
	if cp == nil || kp == nil {
		return nil, nil, fmt.Errorf("%s or its key is not PEM", crt)
	}
	ca, err := x509.ParseCertificate(cp.Bytes)
	if err != nil {
		return nil, nil, err
	}
	k, err := x509.ParsePKCS8PrivateKey(kp.Bytes)
	if err != nil {
		return nil, nil, err
	}
	priv, ok := k.(*ecdsa.PrivateKey)
	if !ok || !ca.IsCA {
		return nil, nil, fmt.Errorf("%s is not an authority orgs made", crt)
	}
	return ca, priv, nil
}

// writePair writes a key (owner only) and then its certificate: a
// certificate with no key beside it is the worse half-written state.
func writePair(crt, key string, der []byte, priv *ecdsa.PrivateKey) error {
	keyDer, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}
	for _, p := range []string{crt, key} {
		if dir := filepath.Dir(p); dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
	}
	if err := os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDer}), 0o600); err != nil {
		return err
	}
	return os.WriteFile(crt, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
}

func hostname() string {
	if h, err := os.Hostname(); err == nil {
		return h
	}
	return "this machine"
}

func init() {
	commands.AddCmd("cert", "make an https certificate for a server on this machine: orgs cert [-ca -host 192.168.1.20]",
		func() commands.Cmd { return &Cert{} })
}
