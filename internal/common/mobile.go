package common

// Wire types for the phone app (/m/, internal/app/orgs/mobile.go).

// MobileChanges is GET /changes: what changed since a reload counter. Full is
// set when the server no longer remembers that far back (or never knew: a
// restart); the client then refetches whatever it shows.
type MobileChanges struct {
	Ok    bool
	Index uint64
	Since uint64
	Full  bool
	// The files read again since Since, each once. A change that is not a
	// file (a canvas board) is the empty string.
	Files []string
}

// MobileConfig is GET /mobile/config: what the phone app needs to start.
type MobileConfig struct {
	Ok      bool
	User    string
	Version string
	Index   uint64
	// The capture template quick add files with, and the entry templates the
	// app may offer instead.
	Capture   string
	Templates []string
	// The query the Inbox tab lists.
	Inbox string
	// The keywords of an ordinary file: the active ones, then the finished.
	TodoKeys []string
	DoneKeys []string
	// Web Push: the server's VAPID public key, empty when push is off.
	PushKey string
	// Whether the map (features.mapView) and voice (voice:) are there.
	Map   bool
	Voice bool
	// Whether money entry (features.ledger) is on.
	Ledger bool
}

// MobileQuick is POST /mobile/quick: a quick add line read the way it would
// be filed, for the preview under the box. At is the phone's wall clock
// (2006-01-02T15:04), so "tomorrow" means the phone's tomorrow.
type MobileQuick struct {
	Text string
	At   string
	// Task: file it with a keyword (the first active one unless the line
	// starts with one). A note is filed without.
	Task bool
}

// MobileQuickParse is what a quick add line says.
type MobileQuickParse struct {
	Ok        bool
	Msg       string `json:",omitempty"`
	Headline  string // as it will be written, keyword included
	Tags      []string
	Priority  string
	Scheduled string // the org timestamp, or ""
	Deadline  string
}

// MobileOp is one edit made on the phone, sent now or kept until the phone is
// back online. It names the heading as the phone last saw it (hash, file,
// title) and, for a keyword change, what the keyword was then: the server
// refuses an edit whose heading has changed under it rather than guess.
type MobileOp struct {
	// Unique per op. A batch sent twice (the answer to the first was lost)
	// applies each op once.
	Id string
	// state, date, capture, clockin, clockout, refile.
	Kind string
	// The phone's wall clock when the edit was made: a date typed as
	// "tomorrow" is the day after this, however late it is sent.
	At string

	Hash  string `json:",omitempty"`
	File  string `json:",omitempty"`
	Title string `json:",omitempty"`

	// state: the keyword the phone saw, and the one wanted.
	From string `json:",omitempty"`
	To   string `json:",omitempty"`
	Note string `json:",omitempty"`

	// date: SCHEDULED or DEADLINE, and what was typed ("fri 2pm", "+1w",
	// "" to clear).
	Name string `json:",omitempty"`
	When string `json:",omitempty"`

	// capture: a quick add line, a body, the template (the configured one
	// when empty), and whether it is a task.
	Text     string `json:",omitempty"`
	Body     string `json:",omitempty"`
	Template string `json:",omitempty"`
	Task     bool   `json:",omitempty"`

	// refile: the heading it goes under, as the phone saw it.
	Target      string `json:",omitempty"`
	TargetFile  string `json:",omitempty"`
	TargetTitle string `json:",omitempty"`
}

// MobileOpResult says what became of one op. Status is done, already (it
// was already so, or this op was applied before), conflict (the heading
// changed; Msg says how) or error.
type MobileOpResult struct {
	Id     string
	Ok     bool
	Status string
	Msg    string `json:",omitempty"`
}

type MobileBatch struct {
	Ops []MobileOp
}

type MobileBatchResult struct {
	Ok      bool
	Results []MobileOpResult
	Index   uint64
}

// MobilePair is POST /mobile/pair's answer: a code a phone trades for a login.
type MobilePair struct {
	Ok      bool
	Msg     string `json:",omitempty"`
	Code    string
	Url     string // the page to open on the phone, code included
	Expires string
}

// MobileRedeem is POST /mobile/pair/redeem (public): the code, and a name for
// the phone so it can be told apart in the device list.
type MobileRedeem struct {
	Code   string
	Device string
}

// MobileLogin is a paired phone's login: a token like POST /login's, renewed
// with POST /refresh.
type MobileLogin struct {
	Ok        bool
	Msg       string `json:",omitempty"`
	Token     string
	ExpiresAt int64 // unix milliseconds
	User      string
	Device    string // the id the phone is known by here
}

// MobileDevice is one paired phone.
type MobileDevice struct {
	Id       string
	Name     string
	User     string
	Paired   string
	LastSeen string `json:",omitempty"`
	Push     bool   // has a push subscription
}

// MobilePushSubscribe is POST /mobile/push/subscribe: a browser's
// PushSubscription.toJSON(), for the device that made it.
type MobilePushSubscribe struct {
	Device       string
	Subscription struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
}
