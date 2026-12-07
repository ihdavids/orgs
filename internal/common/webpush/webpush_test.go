package webpush

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A browser's half: its key pair and auth secret, as a subscription carries them.
func browser(t *testing.T) (*ecdh.PrivateKey, Subscription) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	var s Subscription
	s.Endpoint = "https://push.example.com/send/abc"
	s.Keys.P256dh = b64.EncodeToString(k.PublicKey().Bytes())
	s.Keys.Auth = b64.EncodeToString(auth)
	return k, s
}

// decrypt is what the browser does with a message, written out from RFC 8291.
func decrypt(t *testing.T, body []byte, ua *ecdh.PrivateKey, auth []byte) []byte {
	salt, rs, idlen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	if rs != 4096 || idlen != 65 {
		t.Fatalf("header rs %d idlen %d", rs, idlen)
	}
	asPub := body[21 : 21+idlen]
	as, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := ua.ECDH(as)
	info := append(append([]byte("WebPush: info\x00"), ua.PublicKey().Bytes()...), asPub...)
	ikm, _ := hkdf.Key(sha256.New, shared, auth, string(info), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body[21+idlen:], nil)
	if err != nil {
		t.Fatal(err)
	}
	if plain[len(plain)-1] != 2 {
		t.Fatalf("last record delimiter %d", plain[len(plain)-1])
	}
	return plain[:len(plain)-1]
}

func TestRoundTrip(t *testing.T) {
	ua, sub := browser(t)
	auth, _ := decode(sub.Keys.Auth)
	body, err := Encrypt([]byte(`{"title":"Call the dentist"}`), sub.Keys.P256dh, sub.Keys.Auth)
	if err != nil {
		t.Fatal(err)
	}
	if got := decrypt(t, body, ua, auth); string(got) != `{"title":"Call the dentist"}` {
		t.Fatalf("got %q", got)
	}
}

func TestVapidSignatureVerifies(t *testing.T) {
	keys, err := NewKeys()
	if err != nil {
		t.Fatal(err)
	}
	h, err := vapidAuth("https://fcm.googleapis.com/fcm/send/xyz", keys, "mailto:me@example.com", time.Unix(1000, 0))
	if err != nil {
		t.Fatal(err)
	}
	tok := strings.TrimPrefix(strings.Split(h, ", k=")[0], "vapid t=")
	if k := strings.Split(h, ", k=")[1]; k != keys.Public {
		t.Fatalf("k=%s, want the public key", k)
	}
	parts := strings.Split(tok, ".")
	var claims map[string]interface{}
	raw, _ := b64.DecodeString(parts[1])
	json.Unmarshal(raw, &claims)
	if claims["aud"] != "https://fcm.googleapis.com" || claims["sub"] != "mailto:me@example.com" {
		t.Fatalf("claims %v", claims)
	}
	pub, _ := decode(keys.Public)
	sig, _ := b64.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	pk := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(pub[1:33]), Y: new(big.Int).SetBytes(pub[33:])}
	if !ecdsa.Verify(pk, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("signature does not verify")
	}
}

func TestSend(t *testing.T) {
	ua, sub := browser(t)
	auth, _ := decode(sub.Keys.Auth)
	keys, _ := NewKeys()
	var got []byte
	var hdr http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = io.ReadAll(r.Body)
		hdr = r.Header
		if strings.HasSuffix(r.URL.Path, "/gone") {
			w.WriteHeader(http.StatusGone)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	sub.Endpoint = srv.URL + "/send/1"
	err := Send(context.Background(), srv.Client(), sub, keys, "mailto:a@b.c",
		Message{Payload: []byte("hi"), TTL: 60, Urgency: "high", Topic: "digest"})
	if err != nil {
		t.Fatal(err)
	}
	if string(decrypt(t, got, ua, auth)) != "hi" {
		t.Fatal("payload did not survive")
	}
	if hdr.Get("Content-Encoding") != "aes128gcm" || hdr.Get("TTL") != "60" || hdr.Get("Urgency") != "high" ||
		hdr.Get("Topic") != "digest" || !strings.HasPrefix(hdr.Get("Authorization"), "vapid t=") {
		t.Fatalf("headers %v", hdr)
	}
	sub.Endpoint = srv.URL + "/gone"
	if err := Send(context.Background(), srv.Client(), sub, keys, "mailto:a@b.c", Message{Payload: []byte("x")}); err != ErrGone {
		t.Fatalf("got %v, want ErrGone", err)
	}
}

// The same message, decrypted by http_ece (the web-push npm package's
// decoder): a second reading of the RFC that is not this one. Needs node and
// npm install web-push in the folder ORGS_JSQR names (shared with the qr
// package's check); skipped otherwise.
func TestDecryptsWithWebPushLib(t *testing.T) {
	dir := os.Getenv("ORGS_JSQR")
	if dir == "" {
		t.Skip("ORGS_JSQR not set")
	}
	ua, sub := browser(t)
	body, err := Encrypt([]byte("Deadline today: send the invoice"), sub.Keys.P256dh, sub.Keys.Auth)
	if err != nil {
		t.Fatal(err)
	}
	script := `const ece=require('http_ece'),crypto=require('crypto');
const [priv,pub,auth,body]=process.argv.slice(1).map(s=>Buffer.from(s,'base64url'));
const ecdh=crypto.createECDH('prime256v1');ecdh.setPrivateKey(priv);
process.stdout.write(ece.decrypt(body,{version:'aes128gcm',privateKey:ecdh,authSecret:auth}).toString());`
	cmd := exec.Command("node", "-e", script, b64.EncodeToString(ua.Bytes()), sub.Keys.P256dh, sub.Keys.Auth, b64.EncodeToString(body))
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	if string(out) != "Deadline today: send the invoice" {
		t.Fatalf("http_ece read %q", out)
	}
}
