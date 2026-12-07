package orgs

// Pairing a phone, and the phones that are paired.
//
// `orgs pair` (or worg) asks POST /mobile/pair for a code and shows it as a QR
// code holding https://<server>/m/#pair=<code>. The phone opens that page,
// which trades the code (POST /mobile/pair/redeem, public: the code is the
// credential) for a login - the same token POST /login gives, renewed with
// POST /refresh for as long as server.refreshExpiry allows. Nobody types a
// password on a phone keyboard.
//
// A code works once, for mobile.pairMinutes (10). It is ten characters from
// an alphabet of 32 (50 bits), and after 20 wrong guesses in a minute the
// endpoint refuses everything for a minute, so guessing one in its life is
// not a plan.
//
// The phones are kept in <home>/mobile.json with this server's VAPID keys and
// each phone's push subscription. Forgetting a phone stops its notifications;
// its token still works until it can no longer be renewed (refreshExpiry) -
// to cut a lost phone off at once, change server.orgJWS and orgJWE.

import (
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/webpush"
)

// ---------------------------------------------------------------------------
// The store: keys and devices, in one small json file.
// ---------------------------------------------------------------------------

type mobileDevice struct {
	Id       string
	Name     string
	User     string
	Paired   time.Time
	LastSeen time.Time             `json:",omitempty"`
	Sub      *webpush.Subscription `json:",omitempty"`
}

type mobileState struct {
	Keys    webpush.Keys
	Devices []*mobileDevice
}

var mobileStore = struct {
	sync.Mutex
	loaded bool
	path   string
	st     mobileState
}{}

// mobileStatePath is where the store lives: beside the server's other state
// (the plugin manager's home), else the user config folder.
func mobileStatePath() string {
	if m := Conf().PlugManager; m != nil && m.HomeDir != "" {
		return filepath.Join(m.HomeDir, "mobile.json")
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "orgs", "mobile.json")
}

// withMobileState runs fn on the loaded store, saving afterwards when fn
// says it changed something.
func withMobileState(fn func(st *mobileState) bool) error {
	mobileStore.Lock()
	defer mobileStore.Unlock()
	if !mobileStore.loaded {
		if mobileStore.path == "" {
			mobileStore.path = mobileStatePath()
		}
		if b, err := os.ReadFile(mobileStore.path); err == nil {
			if err := json.Unmarshal(b, &mobileStore.st); err != nil {
				return fmt.Errorf("mobile: %s: %w", mobileStore.path, err)
			}
		}
		mobileStore.loaded = true
	}
	if !fn(&mobileStore.st) {
		return nil
	}
	b, err := json.MarshalIndent(mobileStore.st, "", "  ")
	if err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(mobileStore.path), 0700)
	tmp := mobileStore.path + ".tmp"
	// 0600: the private VAPID key is in it.
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, mobileStore.path)
}

// ---------------------------------------------------------------------------
// Codes.
// ---------------------------------------------------------------------------

// No 0/O, 1/I: a code may be read off a screen and typed.
const pairAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func randomCode(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		b[i] = pairAlphabet[int(b[i])%len(pairAlphabet)]
	}
	return string(b)
}

type pairCode struct {
	user    string
	expires time.Time
}

var pairCodes = struct {
	sync.Mutex
	m map[string]pairCode
	// Wrong guesses this minute, and when refusing everything ends.
	misses     int
	missWindow time.Time
	lockedTill time.Time
}{m: map[string]pairCode{}}

const pairMaxMisses = 20

func pairLife() time.Duration {
	if m := mobileConf().PairMinutes; m > 0 {
		return time.Duration(m) * time.Minute
	}
	return 10 * time.Minute
}

// normCode reads a code as typed: any case, spaces and dashes ignored.
func normCode(s string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(s)))
}

// pairBase is the address the phone should open: mobile.url, else what the
// pairing client reached this server at (it says), else this request's host.
func pairBase(r *http.Request, asked string) string {
	if u := strings.TrimSpace(mobileConf().Url); u != "" {
		return strings.TrimRight(u, "/")
	}
	if u := strings.TrimSpace(asked); strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return strings.TrimRight(u, "/")
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

/* SDOC: API
* POST /mobile/pair — A Code to Pair a Phone
	A one-use code a phone trades for a login, and the page to open on the
	phone with it (=<base>/m/#pair=<code>=). =orgs pair= shows that page as a
	QR code. The code is good for =mobile.pairMinutes= (10).

	*Request Body (JSON):* optional ={"Base": "https://box.tail1234.ts.net"}=,
	the address the phone will reach this server at. =mobile.url= wins over
	it; without either, the address this request came to.

	*Response:* a =MobilePair=: =Code=, =Url=, =Expires=.
EDOC */
func PostMobilePair(w http.ResponseWriter, r *http.Request) {
	user := GetUsername(r)
	if user == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var req struct{ Base string }
	if b, _ := io.ReadAll(io.LimitReader(r.Body, 4096)); len(strings.TrimSpace(string(b))) > 0 {
		json.Unmarshal(b, &req)
	}
	code := randomCode(10)
	exp := time.Now().Add(pairLife())
	pairCodes.Lock()
	now := time.Now()
	for k, v := range pairCodes.m {
		if now.After(v.expires) {
			delete(pairCodes.m, k)
		}
	}
	pairCodes.m[code] = pairCode{user: user, expires: exp}
	pairCodes.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	dynJson(w, common.MobilePair{Ok: true, Code: code, Url: pairBase(r, req.Base) + "/m/#pair=" + code,
		Expires: exp.Format(time.RFC3339)})
}

// takeCode hands back the user a code was made for and forgets the code, or
// "" for a wrong, used or expired one (and counts the miss).
func takeCode(code string, now time.Time) (string, error) {
	pairCodes.Lock()
	defer pairCodes.Unlock()
	if now.Before(pairCodes.lockedTill) {
		return "", fmt.Errorf("too many wrong codes: try again in a minute")
	}
	pc, ok := pairCodes.m[code]
	delete(pairCodes.m, code)
	if ok && now.Before(pc.expires) {
		return pc.user, nil
	}
	if now.Sub(pairCodes.missWindow) > time.Minute {
		pairCodes.missWindow, pairCodes.misses = now, 0
	}
	pairCodes.misses++
	if pairCodes.misses >= pairMaxMisses {
		pairCodes.lockedTill = now.Add(time.Minute)
	}
	return "", fmt.Errorf("that code has been used, has run out or was never made: run orgs pair again")
}

/* SDOC: API
* POST /mobile/pair/redeem — Trade a Pairing Code for a Login
	Public: the code from =POST /mobile/pair= is the credential. Works once.

	*Request Body (JSON):* ={"Code": "...", "Device": "Pixel 8"}=.

	*Response:* a =MobileLogin=: =Token= (use as =Authorization: Bearer=,
	renew with =POST /refresh=), =ExpiresAt= (unix ms), =User=, and =Device=,
	the id this phone is known by (send it as =X-Orgs-Device=).

	*Errors:* =401= for a wrong, used or expired code; =429= after twenty wrong
	codes in a minute, for a minute.
EDOC */
func PostMobileRedeem(w http.ResponseWriter, r *http.Request) {
	var req common.MobileRedeem
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		answerErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	user, err := takeCode(normCode(req.Code), time.Now())
	if err != nil {
		if strings.HasPrefix(err.Error(), "too many") {
			w.WriteHeader(http.StatusTooManyRequests)
		} else {
			w.WriteHeader(http.StatusUnauthorized)
		}
		dynJson(w, common.MobileLogin{Msg: err.Error()})
		return
	}
	token, expires, err := GenerateEncryptedToken(user)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mobile pair: token: %v\n", err)
		w.WriteHeader(http.StatusInternalServerError)
		dynJson(w, common.MobileLogin{Msg: "could not make a login"})
		return
	}
	name := strings.TrimSpace(req.Device)
	if len(name) > 60 {
		name = name[:60]
	}
	if name == "" {
		name = "phone"
	}
	dev := &mobileDevice{Id: randomCode(12), Name: name, User: user, Paired: time.Now()}
	if err := withMobileState(func(st *mobileState) bool {
		st.Devices = append(st.Devices, dev)
		return true
	}); err != nil {
		fmt.Fprintf(os.Stderr, "mobile pair: %v\n", err)
	}
	fmt.Fprintf(os.Stderr, "mobile: paired %q for %s\n", name, user)
	dynJson(w, common.MobileLogin{Ok: true, Token: token, ExpiresAt: expires.UnixMilli(), User: user, Device: dev.Id})
}

// ---------------------------------------------------------------------------
// Devices.
// ---------------------------------------------------------------------------

// touchDevice notes that a phone was heard from (X-Orgs-Device), writing the
// store at most hourly for it: the last seen time is for a person reading the
// device list, not to the second.
func touchDevice(r *http.Request) {
	id := r.Header.Get("X-Orgs-Device")
	if id == "" {
		return
	}
	user := GetUsername(r)
	now := time.Now()
	withMobileState(func(st *mobileState) bool {
		for _, d := range st.Devices {
			if d.Id == id && d.User == user {
				if now.Sub(d.LastSeen) < time.Hour {
					return false
				}
				d.LastSeen = now
				return true
			}
		}
		return false
	})
}

func deviceOut(d *mobileDevice) common.MobileDevice {
	out := common.MobileDevice{Id: d.Id, Name: d.Name, User: d.User, Paired: d.Paired.Format(time.RFC3339), Push: d.Sub != nil}
	if !d.LastSeen.IsZero() {
		out.LastSeen = d.LastSeen.Format(time.RFC3339)
	}
	return out
}

/* SDOC: API
* GET /mobile/devices — Paired Phones
	The phones paired for the logged in user: =Id=, =Name=, =Paired=,
	=LastSeen= and =Push= (whether it gets notifications).

	=DELETE /mobile/devices?id=<Id>= forgets one, and its notifications stop.
	Its login still renews until =server.refreshExpiry= runs out; change
	=orgJWS= and =orgJWE= to end every login at once.
EDOC */
func RequestMobileDevices(w http.ResponseWriter, r *http.Request) {
	user := GetUsername(r)
	out := []common.MobileDevice{}
	withMobileState(func(st *mobileState) bool {
		for _, d := range st.Devices {
			if d.User == user {
				out = append(out, deviceOut(d))
			}
		}
		return false
	})
	dynJson(w, out)
}

func DeleteMobileDevice(w http.ResponseWriter, r *http.Request) {
	user, id := GetUsername(r), r.URL.Query().Get("id")
	gone := false
	err := withMobileState(func(st *mobileState) bool {
		keep := st.Devices[:0]
		for _, d := range st.Devices {
			if d.Id == id && d.User == user {
				gone = true
				continue
			}
			keep = append(keep, d)
		}
		st.Devices = keep
		return gone
	})
	switch {
	case err != nil:
		answerErr(w, err)
	case !gone:
		w.WriteHeader(http.StatusNotFound)
		dynJson(w, common.ResultMsg{Msg: "no such device"})
	default:
		dynJson(w, common.ResultMsg{Ok: true, Msg: "forgotten"})
	}
}

// ---------------------------------------------------------------------------
// The certificate a phone trusts, for a server on its own https.
// ---------------------------------------------------------------------------

// mobileCAPath is the certificate a phone should trust: orgs-ca.crt beside
// servercrt (`orgs cert -ca` writes it), else servercrt itself when it is
// its own authority (plain `orgs cert`), else "" - a certificate from a real
// authority needs nothing installed, and one from somebody else's is theirs
// to hand out.
func mobileCAPath() string {
	if Conf().Server == nil || Conf().Server.ServerCrt == "" {
		return ""
	}
	crt := Conf().Server.ServerCrt
	ca := filepath.Join(filepath.Dir(crt), "orgs-ca.crt")
	for _, p := range []string{ca, crt} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		blk, _ := pem.Decode(b)
		if blk == nil || blk.Type != "CERTIFICATE" {
			continue
		}
		if c, err := x509.ParseCertificate(blk.Bytes); err == nil && c.IsCA {
			return p
		}
	}
	return ""
}

/* SDOC: API
* GET /mobile/ca.crt — The Certificate to Trust on a Phone
	Public, and over plain http too, because it is fetched by a phone that does
	not trust this server's https yet (the phone app over your own VPN, see
	the phone app guide). Answers the authority =orgs cert -ca= made
	(=orgs-ca.crt= beside =servercrt=), or =servercrt= itself when it is a
	self-signed one from plain =orgs cert=, as =application/x-x509-ca-cert= -
	never a key. =404= when the server's certificate needs nothing installed
	or is not one orgs made.
EDOC */
func RequestMobileCA(w http.ResponseWriter, r *http.Request) {
	p := mobileCAPath()
	b, err := os.ReadFile(p)
	if p == "" || err != nil {
		http.Error(w, "no certificate of orgs' own to trust here: make one with  orgs cert -ca -host <address>", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="orgs-ca.crt"`)
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}
