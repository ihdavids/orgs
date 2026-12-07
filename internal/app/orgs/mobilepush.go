package orgs

// Notifications on a paired phone, by Web Push.
//
// Every `notify` event (reminders, the deadline digest, a watch's match, a
// focus phase ending - notifydeliver.go) is also sent to each subscribed
// phone of the user it is for (everybody's, when it names nobody). The phone
// holds no connection for it: the push service (FCM, for Chrome on Android)
// wakes the app's service worker, which shows the notification. That is the
// whole battery story - a phone in a pocket costs this server nothing and the
// phone nothing until something is worth saying.
//
// The VAPID key pair is made on first use and kept in mobile.json; a phone
// subscribes against the public half (GET /mobile/config's PushKey). Changing
// the keys would orphan every subscription, so they are never rotated here.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/webpush"
)

func pushOn() bool {
	p := mobileConf().Push
	return p == nil || *p
}

// pushKeys is this server's VAPID key pair, made the first time it is asked for.
func pushKeys() (webpush.Keys, error) {
	var keys webpush.Keys
	var mkErr error
	err := withMobileState(func(st *mobileState) bool {
		if st.Keys.Private != "" {
			keys = st.Keys
			return false
		}
		st.Keys, mkErr = webpush.NewKeys()
		keys = st.Keys
		return mkErr == nil
	})
	if mkErr != nil {
		return keys, mkErr
	}
	return keys, err
}

func pushContact() string {
	if c := strings.TrimSpace(mobileConf().Contact); c != "" {
		return c
	}
	return "mailto:orgs@localhost"
}

// The payload the service worker reads (mobile/sw.js): small, since a push
// is capped near 4 KB and a phone shows two lines anyway.
type pushPayload struct {
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	Tag      string `json:"tag,omitempty"`
	Hash     string `json:"hash,omitempty"`
	File     string `json:"file,omitempty"`
	Headline string `json:"headline,omitempty"`
	Urgent   bool   `json:"urgent,omitempty"`
}

var pushTopicRe = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// pushMessage turns a notify event into a push. A group becomes the topic, so
// a phone that was off gets the newest digest rather than every one.
func pushMessage(e Event) webpush.Message {
	p := pushPayload{Title: e.Title, Body: e.Msg, Tag: e.Group, Hash: e.Hash, File: e.File,
		Headline: e.Headline, Urgent: e.Urgency == "critical"}
	if p.Title == "" {
		p.Title = "orgs"
	}
	if r := []rune(p.Body); len(r) > 600 {
		p.Body = string(r[:600]) + "…"
	}
	b, _ := json.Marshal(p)
	m := webpush.Message{Payload: b, TTL: 6 * 3600, Urgency: "normal"}
	switch e.Urgency {
	case "critical":
		m.Urgency = "high"
	case "low":
		m.Urgency = "low"
	}
	if e.Group != "" {
		t := pushTopicRe.ReplaceAllString(e.Group, "_")
		if len(t) > 32 {
			t = t[:32]
		}
		m.Topic = t
	}
	return m
}

// pushSend, when set, replaces the real send: tests watch what would go out.
// Nil rather than the default, which reads the config (an initialisation cycle).
var pushSend func(sub webpush.Subscription, keys webpush.Keys, m webpush.Message) error

func pushSendNow(sub webpush.Subscription, keys webpush.Keys, m webpush.Message) error {
	if pushSend != nil {
		return pushSend(sub, keys, m)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return webpush.Send(ctx, nil, sub, keys, pushContact(), m)
}

// pushEvent sends a notify event to the phones it is for. Called from
// Publish on its own goroutine.
func pushEvent(e Event) {
	if !pushOn() {
		return
	}
	var subs []webpush.Subscription
	var ids []string
	withMobileState(func(st *mobileState) bool {
		for _, d := range st.Devices {
			if d.Sub != nil && (e.User == "" || e.User == d.User) {
				subs = append(subs, *d.Sub)
				ids = append(ids, d.Id)
			}
		}
		return false
	})
	if len(subs) == 0 {
		return
	}
	keys, err := pushKeys()
	if err != nil {
		fmt.Fprintf(os.Stderr, "push: %v\n", err)
		return
	}
	m := pushMessage(e)
	for i, s := range subs {
		err := pushSendNow(s, keys, m)
		switch {
		case errors.Is(err, webpush.ErrGone):
			// The phone unsubscribed or the app was removed: stop trying.
			dropSubscription(ids[i], s.Endpoint)
		case err != nil:
			fmt.Fprintf(os.Stderr, "push to %s: %v\n", ids[i], err)
		}
	}
}

func dropSubscription(device, endpoint string) bool {
	dropped := false
	withMobileState(func(st *mobileState) bool {
		for _, d := range st.Devices {
			if (device == "" || d.Id == device) && d.Sub != nil && d.Sub.Endpoint == endpoint {
				d.Sub = nil
				dropped = true
			}
		}
		return dropped
	})
	return dropped
}

// A push endpoint is the browser vendor's: https, and never this server's own
// network (a subscription is the phone's word, and the server posts to it).
func pushEndpointOk(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil && localImagesBlockedIP(ip) {
		return false
	}
	return true
}

/* SDOC: API
* POST /mobile/push/subscribe — Notifications on This Phone
	Keeps a browser's push subscription (=PushSubscription.toJSON()=) for a
	paired phone, so =notify= events reach it as notifications.

	*Request Body (JSON):* ={"Device": "<id from pairing>", "Subscription": {"endpoint": "https://...", "keys": {"p256dh": "...", "auth": "..."}}}=

	=POST /mobile/push/unsubscribe= with ={"Device": ..., "Endpoint": ...}= stops
	them. =POST /mobile/push/test= sends one to every phone of the logged in
	user and answers how many it went to.
EDOC */
func PostPushSubscribe(w http.ResponseWriter, r *http.Request) {
	var req common.MobilePushSubscribe
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		answerErr(w, err)
		return
	}
	s := req.Subscription
	if !pushEndpointOk(s.Endpoint) || s.Keys.P256dh == "" || s.Keys.Auth == "" {
		w.WriteHeader(http.StatusBadRequest)
		dynJson(w, common.ResultMsg{Msg: "not a push subscription (an https endpoint and its keys)"})
		return
	}
	// A subscription that cannot be encrypted for is refused now, not at the
	// first reminder.
	if _, err := webpush.Encrypt([]byte("x"), s.Keys.P256dh, s.Keys.Auth); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		dynJson(w, common.ResultMsg{Msg: err.Error()})
		return
	}
	user := GetUsername(r)
	sub := &webpush.Subscription{Endpoint: s.Endpoint}
	sub.Keys.P256dh, sub.Keys.Auth = s.Keys.P256dh, s.Keys.Auth
	found := false
	err := withMobileState(func(st *mobileState) bool {
		for _, d := range st.Devices {
			if d.Id == req.Device && d.User == user {
				d.Sub, found = sub, true
			}
		}
		return found
	})
	switch {
	case err != nil:
		answerErr(w, err)
	case !found:
		w.WriteHeader(http.StatusNotFound)
		dynJson(w, common.ResultMsg{Msg: "this phone is not paired (or was forgotten): pair it again"})
	default:
		dynJson(w, common.ResultMsg{Ok: true, Msg: "notifications on"})
	}
}

func PostPushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var req struct{ Device, Endpoint string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		answerErr(w, err)
		return
	}
	dropSubscription(req.Device, req.Endpoint)
	dynJson(w, common.ResultMsg{Ok: true, Msg: "notifications off"})
}

func PostPushTest(w http.ResponseWriter, r *http.Request) {
	user := GetUsername(r)
	n := 0
	withMobileState(func(st *mobileState) bool {
		for _, d := range st.Devices {
			if d.Sub != nil && d.User == user {
				n++
			}
		}
		return false
	})
	if n == 0 {
		dynJson(w, common.ResultMsg{Msg: "no phone of yours has notifications on"})
		return
	}
	if !pushOn() {
		dynJson(w, common.ResultMsg{Msg: "mobile.push is off in the yaml"})
		return
	}
	// Straight through, not as a notify event: a test from the phone should
	// not pop on the server's desktop too.
	go pushEvent(Event{Kind: EventNotify, Title: "orgs", Msg: "Notifications are working.", Group: "test", User: user})
	dynJson(w, common.ResultMsg{Ok: true, Msg: fmt.Sprintf("sent to %d phone(s)", n)})
}
