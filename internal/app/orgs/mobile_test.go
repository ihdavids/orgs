package orgs

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/webpush"
)

// A Saturday evening, so "tomorrow", "mon" and "fri" each land on a day the
// test can name.
var mobileAt = "2026-12-05T22:30"

func TestQuickAdd(t *testing.T) {
	loadOrg(t, map[string]string{"x.org": "* a\n"})
	now := mobileNow(mobileAt)
	cases := []struct {
		text      string
		task      bool
		headline  string
		sched, dl string
		tags      []string
		prio      string
	}{
		{"Call the dentist fri 2pm #health !a", true, "TODO Call the dentist", "<2026-12-11 Fri 14:00>", "", []string{"health"}, "A"},
		{"buy milk tomorrow", true, "TODO buy milk", "<2026-12-06 Sun>", "", nil, ""},
		{"dentist on mon", true, "TODO dentist", "<2026-12-07 Mon>", "", nil, ""},
		{"send invoice due fri", true, "TODO send invoice", "", "<2026-12-11 Fri>", nil, ""},
		{"read chapter 3", true, "TODO read chapter 3", "", "", nil, ""},
		{"DONE already did it", true, "DONE already did it", "", "", nil, ""},
		{"a thought about trees", false, "a thought about trees", "", "", nil, ""},
		{"Monday", true, "TODO Monday", "", "", nil, ""},
		{"water plants +2d [#B] #home:garden", true, "TODO water plants", "<2026-12-07 Mon>", "", []string{"home", "garden"}, "B"},
	}
	for _, c := range cases {
		q := parseQuick(c.text, c.task, now)
		if q.Headline != c.headline || q.Scheduled != c.sched || q.Deadline != c.dl || q.Priority != c.prio ||
			strings.Join(q.Tags, ",") != strings.Join(c.tags, ",") {
			t.Errorf("%q:\n got %q sched %q dl %q tags %v prio %q\nwant %q sched %q dl %q tags %v prio %q",
				c.text, q.Headline, q.Scheduled, q.Deadline, q.Tags, q.Priority, c.headline, c.sched, c.dl, c.tags, c.prio)
		}
	}
	if q := parseQuick("  ", true, now); q.Ok {
		t.Error("an empty line should not file")
	}
}

func TestChangesSince(t *testing.T) {
	changeLog.Lock()
	ring, floor, started, first := changeLog.ring, changeLog.floor, changeLog.started, changeLog.first
	changeLog.ring, changeLog.floor, changeLog.started, changeLog.first = nil, 0, false, 0
	changeLog.Unlock()
	t.Cleanup(func() {
		changeLog.Lock()
		changeLog.ring, changeLog.floor, changeLog.started, changeLog.first = ring, floor, started, first
		changeLog.Unlock()
	})
	noteFileChange(5, "a.org")
	noteFileChange(6, "b.org")
	noteFileChange(7, "a.org")
	if c := changesSince(7, 7); c.Full || len(c.Files) != 0 {
		t.Errorf("nothing changed: %+v", c)
	}
	if c := changesSince(5, 7); c.Full || strings.Join(c.Files, ",") != "b.org,a.org" {
		t.Errorf("since 5: %+v", c)
	}
	if c := changesSince(0, 7); !c.Full {
		t.Errorf("a fresh client starts again: %+v", c)
	}
	if c := changesSince(9, 7); !c.Full {
		t.Errorf("an index from before a restart starts again: %+v", c)
	}
	if c := changesSince(2, 7); !c.Full {
		t.Errorf("from before the log began: %+v", c)
	}
	for i := uint64(8); i < 8+changeLogSize; i++ {
		noteFileChange(i, "c.org")
	}
	if c := changesSince(6, 7+changeLogSize); !c.Full {
		t.Errorf("pushed out of the ring: %+v", c)
	}
}

func batch(t *testing.T, ops ...common.MobileOp) common.MobileBatchResult {
	t.Helper()
	b, _ := json.Marshal(common.MobileBatch{Ops: ops})
	w := httptest.NewRecorder()
	PostMobileBatch(w, httptest.NewRequest("POST", "/mobile/batch", bytes.NewReader(b)))
	var out common.MobileBatchResult
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("batch answer: %v %s", err, w.Body.String())
	}
	if len(out.Results) != len(ops) {
		t.Fatalf("%d results for %d ops", len(out.Results), len(ops))
	}
	return out
}

func TestMobileBatch(t *testing.T) {
	paths := loadOrg(t, map[string]string{"todo.org": `* Inbox
* Work
** TODO Write report
** TODO Call Sam
** TODO Twin
* Home
** TODO Twin
`})
	p := paths["todo.org"]
	_, report := secAt(t, p, "Work", "Write report")
	_, sam := secAt(t, p, "Work", "Call Sam")
	_, inbox := secAt(t, p, "Inbox")
	old := Conf().Server.CaptureTemplates
	Conf().Server.CaptureTemplates = []common.CaptureTemplate{{Name: "Quick", Type: "entry",
		CapTarget: common.Target{Type: "file+headline", Filename: p, Id: "Inbox"}}}
	t.Cleanup(func() { Conf().Server.CaptureTemplates = old })

	// A keyword change, then the same op again: applied once.
	done := common.MobileOp{Id: "op1", Kind: "state", At: mobileAt, Hash: report.Hash, File: p, Title: "Write report", From: "TODO", To: "DONE"}
	if r := batch(t, done).Results[0]; !r.Ok || r.Status != "done" {
		t.Fatalf("state: %+v", r)
	}
	if r := batch(t, done).Results[0]; !r.Ok || r.Status != "already" {
		t.Fatalf("the same op twice: %+v", r)
	}
	if got := readOrg(t, p); !strings.Contains(got, "** DONE Write report") {
		t.Fatalf("not done:\n%s", got)
	}

	// The phone saw TODO; somebody made it WAITING... here, DONE elsewhere,
	// and the phone wants NEXT: refused, not applied.
	if r := batch(t, common.MobileOp{Id: "op2", Kind: "state", At: mobileAt, Hash: report.Hash, File: p,
		Title: "Write report", From: "TODO", To: "CANCELLED"}).Results[0]; r.Ok || r.Status != "conflict" {
		t.Fatalf("a stale keyword should conflict: %+v", r)
	}

	// A notification's Done button: any keyword, the file's done word.
	if r := batch(t, common.MobileOp{Id: "op3", Kind: "state", At: mobileAt, Hash: sam.Hash, File: p,
		Title: "Call Sam", From: "*", To: "*done"}).Results[0]; !r.Ok || r.Status != "done" {
		t.Fatalf("wildcard: %+v", r)
	}

	// A stale hash finds its heading by title; two headings with the title
	// are a conflict, not a guess.
	if r := batch(t, common.MobileOp{Id: "op4", Kind: "state", At: mobileAt, Hash: "nope", File: p,
		Title: "Twin", From: "TODO", To: "DONE"}).Results[0]; r.Status != "conflict" || !strings.Contains(r.Msg, "2 headings") {
		t.Fatalf("ambiguous title: %+v", r)
	}

	// "tomorrow" is the day after the phone's clock, not the server's.
	_, sam = secAt(t, p, "Work", "Call Sam")
	if r := batch(t, common.MobileOp{Id: "op5", Kind: "date", At: mobileAt, Hash: sam.Hash, File: p,
		Title: "Call Sam", Name: "SCHEDULED", When: "tomorrow"}).Results[0]; !r.Ok {
		t.Fatalf("date: %+v", r)
	}
	if got := readOrg(t, p); !strings.Contains(got, "SCHEDULED: <2026-12-06 Sun>") {
		t.Fatalf("scheduled against the phone's clock:\n%s", got)
	}

	// Quick add into the template's heading, dates and tags read.
	if r := batch(t, common.MobileOp{Id: "op6", Kind: "capture", At: mobileAt, Text: "Buy stamps mon #errand", Task: true, Body: "the nice ones"}).Results[0]; !r.Ok {
		t.Fatalf("capture: %+v", r)
	}
	got := readOrg(t, p)
	for _, want := range []string{"** TODO Buy stamps", ":errand:", "SCHEDULED: <2026-12-07 Mon>", "the nice ones"} {
		if !strings.Contains(got, want) {
			t.Errorf("capture wrote no %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "Buy stamps") > strings.Index(got, "* Work") {
		t.Errorf("filed outside Inbox:\n%s", got)
	}

	// Refile Twin under Work to Inbox... the Home one, by its hash.
	_, homeTwin := secAt(t, p, "Home", "Twin")
	_, inbox = secAt(t, p, "Inbox")
	if r := batch(t, common.MobileOp{Id: "op7", Kind: "refile", At: mobileAt, Hash: homeTwin.Hash, File: p, Title: "Twin",
		Target: inbox.Hash, TargetFile: p, TargetTitle: "Inbox"}).Results[0]; !r.Ok {
		t.Fatalf("refile: %+v", r)
	}
	got = readOrg(t, p)
	if !strings.Contains(got[:strings.Index(got, "* Work")], "Twin") || strings.Contains(got[strings.Index(got, "* Home"):], "Twin") {
		t.Errorf("refile did not move it:\n%s", got)
	}

	if r := batch(t, common.MobileOp{Kind: "state"}).Results[0]; r.Ok {
		t.Error("an op with no Id should be refused")
	}
}

func withMobileStore(t *testing.T) {
	t.Helper()
	mobileStore.Lock()
	mobileStore.loaded, mobileStore.path, mobileStore.st = false, filepath.Join(t.TempDir(), "mobile.json"), mobileState{}
	mobileStore.Unlock()
	t.Cleanup(func() {
		mobileStore.Lock()
		mobileStore.loaded, mobileStore.path, mobileStore.st = false, "", mobileState{}
		mobileStore.Unlock()
	})
}

func asUser(r *http.Request, user string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), contextKeyUsername, user))
}

func TestPairAndPush(t *testing.T) {
	loadOrg(t, map[string]string{"x.org": "* a\n"})
	withMobileStore(t)
	old := *Conf().Server
	Conf().Server.Mobile = common.MobileSettings{}
	// Keys a token can be made with (a test config has none).
	Conf().Server.OrgJWS, Conf().Server.OrgJWE, Conf().Server.OrgSalt =
		Conf().Server.RandomKeyVal(), Conf().Server.RandomKeyVal(), Conf().Server.RandomKeyVal()
	t.Cleanup(func() { *Conf().Server = old })

	w := httptest.NewRecorder()
	PostMobilePair(w, asUser(httptest.NewRequest("POST", "http://box:8010/mobile/pair", strings.NewReader(`{"Base":"https://box.ts.net/"}`)), "ian"))
	var pair common.MobilePair
	json.Unmarshal(w.Body.Bytes(), &pair)
	if !pair.Ok || len(pair.Code) != 10 || pair.Url != "https://box.ts.net/m/#pair="+pair.Code {
		t.Fatalf("pair: %+v", pair)
	}

	redeem := func(code string) (int, common.MobileLogin) {
		w := httptest.NewRecorder()
		PostMobileRedeem(w, httptest.NewRequest("POST", "/mobile/pair/redeem", strings.NewReader(`{"Code":"`+code+`","Device":"Pixel"}`)))
		var l common.MobileLogin
		json.Unmarshal(w.Body.Bytes(), &l)
		return w.Code, l
	}
	// Typed in lower case with a dash: still the code.
	typed := strings.ToLower(pair.Code[:4] + "-" + pair.Code[4:])
	code, login := redeem(typed)
	if code != 200 || !login.Ok || login.Token == "" || login.User != "ian" || login.Device == "" {
		t.Fatalf("redeem: %d %+v", code, login)
	}
	claims := &Claims{}
	if _, err := ValidateEncryptedToken(login.Token, claims); err != nil || claims.Username != "ian" {
		t.Fatalf("token: %v %+v", err, claims)
	}
	if code, _ := redeem(pair.Code); code != http.StatusUnauthorized {
		t.Fatalf("a code works once, got %d", code)
	}

	// Subscribe the phone, then a notify event reaches it, encrypted for it.
	sub := pushBrowser(t)
	body, _ := json.Marshal(map[string]interface{}{"Device": login.Device, "Subscription": sub})
	w = httptest.NewRecorder()
	PostPushSubscribe(w, asUser(httptest.NewRequest("POST", "/mobile/push/subscribe", bytes.NewReader(body)), "ian"))
	if !strings.Contains(w.Body.String(), `"Ok":true`) {
		t.Fatalf("subscribe: %s", w.Body.String())
	}
	sent := make(chan webpush.Message, 4)
	pushSend = func(s webpush.Subscription, keys webpush.Keys, m webpush.Message) error {
		if s.Endpoint != "https://fcm.googleapis.com/fcm/send/abc" || keys.Public == "" {
			t.Errorf("sent to %s with %+v", s.Endpoint, keys)
		}
		sent <- m
		return nil
	}
	t.Cleanup(func() { pushSend = nil })
	pushEvent(Event{Kind: EventNotify, Title: "Deadline", Msg: "Send the invoice", Group: "digest:today", Urgency: "critical", Hash: "h1"})
	select {
	case m := <-sent:
		var p pushPayload
		json.Unmarshal(m.Payload, &p)
		if p.Title != "Deadline" || p.Body != "Send the invoice" || p.Hash != "h1" || !p.Urgent || m.Urgency != "high" || m.Topic != "digest_today" {
			t.Errorf("payload %+v message %+v", p, m)
		}
	case <-time.After(time.Second):
		t.Fatal("nothing pushed")
	}
	// Somebody else's notification is not pushed to this phone.
	pushEvent(Event{Kind: EventNotify, Title: "theirs", User: "bob"})
	select {
	case m := <-sent:
		t.Fatalf("pushed bob's note to ian: %s", m.Payload)
	default:
	}
	// The push service says the subscription is gone: it is dropped.
	pushSend = func(webpush.Subscription, webpush.Keys, webpush.Message) error { return webpush.ErrGone }
	pushEvent(Event{Kind: EventNotify, Title: "x"})
	w = httptest.NewRecorder()
	RequestMobileDevices(w, asUser(httptest.NewRequest("GET", "/mobile/devices", nil), "ian"))
	var devs []common.MobileDevice
	json.Unmarshal(w.Body.Bytes(), &devs)
	if len(devs) != 1 || devs[0].Push || devs[0].Name != "Pixel" {
		t.Fatalf("devices after gone: %+v", devs)
	}
}

func TestPairGuessing(t *testing.T) {
	pairCodes.Lock()
	pairCodes.misses, pairCodes.lockedTill, pairCodes.missWindow = 0, time.Time{}, time.Time{}
	pairCodes.m["GOODCODE22"] = pairCode{user: "ian", expires: time.Now().Add(5 * time.Minute)}
	pairCodes.Unlock()
	now := time.Now()
	for i := 0; i < pairMaxMisses; i++ {
		takeCode("WRONGCODE2", now)
	}
	if _, err := takeCode("GOODCODE22", now); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Fatalf("after %d misses the right code should wait: %v", pairMaxMisses, err)
	}
	if u, err := takeCode("GOODCODE22", now.Add(61*time.Second)); err != nil || u != "ian" {
		t.Fatalf("a minute later: %q %v", u, err)
	}
	pairCodes.Lock()
	pairCodes.misses, pairCodes.lockedTill = 0, time.Time{}
	pairCodes.Unlock()
}

func pushBrowser(t *testing.T) map[string]interface{} {
	t.Helper()
	keys, _ := webpush.NewKeys() // any P-256 public key will do as the browser's
	return map[string]interface{}{"endpoint": "https://fcm.googleapis.com/fcm/send/abc",
		"keys": map[string]string{"p256dh": keys.Public, "auth": "AAAAAAAAAAAAAAAAAAAAAA"}}
}

func writeTestCert(t *testing.T, path string, isCA bool) {
	t.Helper()
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "t"},
		NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), BasicConstraintsValid: true, IsCA: isCA}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644)
}

// The phone downloads the authority, never a key, and only one orgs made.
func TestMobileCA(t *testing.T) {
	loadOrg(t, map[string]string{"x.org": "* a\n"})
	dir := t.TempDir()
	old := *Conf().Server
	t.Cleanup(func() { *Conf().Server = old })
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		RequestMobileCA(w, httptest.NewRequest("GET", "/mobile/ca.crt", nil))
		return w
	}
	Conf().Server.ServerCrt = filepath.Join(dir, "server.crt")
	if w := get(); w.Code != http.StatusNotFound {
		t.Fatalf("no certificate: %d", w.Code)
	}
	// A server certificate that is not an authority (a real one): nothing.
	writeTestCert(t, Conf().Server.ServerCrt, false)
	os.WriteFile(filepath.Join(dir, "server.key"), []byte("-----BEGIN PRIVATE KEY-----\nsecret\n"), 0600)
	if w := get(); w.Code != http.StatusNotFound {
		t.Fatalf("a leaf certificate was handed out: %d", w.Code)
	}
	// orgs cert -ca: the authority beside it.
	writeTestCert(t, filepath.Join(dir, "orgs-ca.crt"), true)
	w := get()
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/x-x509-ca-cert" ||
		!strings.Contains(w.Body.String(), "BEGIN CERTIFICATE") || strings.Contains(w.Body.String(), "PRIVATE") {
		t.Fatalf("authority: %d %v %q", w.Code, w.Header(), w.Body.String())
	}
}
