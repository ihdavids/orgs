// Package webpush sends a Web Push message: the payload encrypted for one
// browser (RFC 8291, aes128gcm content coding of RFC 8188) and the request
// signed with this server's VAPID key (RFC 8292).
//
// This is how a phone hears about a reminder without holding a connection
// open. The browser vendor's push service (FCM for Chrome on Android) keeps
// the one connection the phone already has; the server posts to it, and the
// phone wakes the page's service worker long enough to show a notification.
//
// Standard library only: P-256 ECDH, HKDF, AES-GCM and ES256 are all in it.
// TestDecryptsWithWebPushLib checks the output against the web-push npm
// package, which was written by somebody else from the same RFCs.
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Subscription is what a browser's PushManager.subscribe() answers, as
// PushSubscription.toJSON() writes it.
type Subscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// Keys is a VAPID key pair, both halves base64url without padding: the
// private scalar (32 bytes) and the uncompressed public point (65 bytes). The
// public half is what a page hands PushManager.subscribe as
// applicationServerKey.
type Keys struct {
	Private string `json:"private"`
	Public  string `json:"public"`
}

var b64 = base64.RawURLEncoding

// decode takes base64url with or without padding, and the standard alphabet
// too: browsers write the url-safe one, but people paste.
func decode(s string) ([]byte, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	s = strings.NewReplacer("+", "-", "/", "_").Replace(s)
	return b64.DecodeString(s)
}

// NewKeys makes a VAPID key pair.
func NewKeys() (Keys, error) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return Keys{}, err
	}
	return Keys{Private: b64.EncodeToString(k.Bytes()), Public: b64.EncodeToString(k.PublicKey().Bytes())}, nil
}

// Encrypt is the body of a push message carrying plaintext to the browser
// whose keys are p256dh (its public key) and auth (its secret).
func Encrypt(plaintext []byte, p256dh, auth string) ([]byte, error) {
	uaPub, err := decode(p256dh)
	if err != nil {
		return nil, fmt.Errorf("webpush: p256dh: %w", err)
	}
	secret, err := decode(auth)
	if err != nil {
		return nil, fmt.Errorf("webpush: auth: %w", err)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return encrypt(plaintext, uaPub, secret, as, salt)
}

func encrypt(plaintext, uaPub, authSecret []byte, as *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	ua, err := ecdh.P256().NewPublicKey(uaPub)
	if err != nil {
		return nil, fmt.Errorf("webpush: p256dh: %w", err)
	}
	shared, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPub := as.PublicKey().Bytes()
	// RFC 8291 3.4: the input keying material mixes the auth secret with the
	// shared secret, bound to both public keys.
	info := append(append([]byte("WebPush: info\x00"), uaPub...), asPub...)
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, string(info), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// One record: the text and the 0x02 delimiter that says it is the last.
	const rs = 4096
	if len(plaintext)+1+16 > rs {
		return nil, errors.New("webpush: payload too large for one record")
	}
	rec := append(append([]byte{}, plaintext...), 0x02)
	var hdr bytes.Buffer
	hdr.Write(salt)
	binary.Write(&hdr, binary.BigEndian, uint32(rs))
	hdr.WriteByte(byte(len(asPub)))
	hdr.Write(asPub)
	return gcm.Seal(hdr.Bytes(), nonce, rec, nil), nil
}

// vapidAuth is the Authorization header for a push to endpoint: a JWT for the
// push service's origin, signed with the private key, and the public key.
func vapidAuth(endpoint string, keys Keys, subject string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("webpush: bad endpoint %q", endpoint)
	}
	d, err := decode(keys.Private)
	if err != nil {
		return "", fmt.Errorf("webpush: private key: %w", err)
	}
	pk, err := ecdh.P256().NewPrivateKey(d)
	if err != nil {
		return "", fmt.Errorf("webpush: private key: %w", err)
	}
	pub := pk.PublicKey().Bytes() // 0x04 || X || Y
	priv := &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{Curve: elliptic.P256(),
			X: new(big.Int).SetBytes(pub[1:33]), Y: new(big.Int).SetBytes(pub[33:65])},
		D: new(big.Int).SetBytes(d),
	}
	head := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(map[string]interface{}{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": subject,
	})
	signing := head + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, priv, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + signing + "." + b64.EncodeToString(sig) + ", k=" + b64.EncodeToString(pub), nil
}

// Message is one push: the payload and how the push service should treat it.
type Message struct {
	Payload []byte
	// Seconds the push service keeps it for a phone that is off; 0 means
	// deliver now or never.
	TTL int
	// very-low, low, normal or high (RFC 8030 5.3). A phone in battery saver
	// delivers only high at once.
	Urgency string
	// Messages with one topic replace each other while waiting for delivery,
	// so a phone that was off gets the latest digest, not every one.
	Topic string
}

// ErrGone is a subscription the push service no longer knows (404, 410): the
// browser unsubscribed or the app was removed. Forget it.
var ErrGone = errors.New("webpush: subscription gone")

// Send delivers m to sub. subject is a mailto: or https: contact for the push
// service's operators, as RFC 8292 asks.
func Send(ctx context.Context, client *http.Client, sub Subscription, keys Keys, subject string, m Message) error {
	body, err := Encrypt(m.Payload, sub.Keys.P256dh, sub.Keys.Auth)
	if err != nil {
		return err
	}
	auth, err := vapidAuth(sub.Endpoint, keys, subject, time.Now())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", fmt.Sprint(m.TTL))
	if m.Urgency != "" {
		req.Header.Set("Urgency", m.Urgency)
	}
	if m.Topic != "" {
		req.Header.Set("Topic", m.Topic)
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrGone
	case resp.StatusCode >= 300:
		return fmt.Errorf("webpush: %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return nil
}
