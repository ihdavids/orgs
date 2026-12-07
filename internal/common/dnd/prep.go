package dnd

import (
	"path"
	"regexp"
	"strings"
	"time"
)

// Prep: what the DM carries from one session to the next - loose threads and
// the people the party has met - and the little grammar the table's note box
// speaks so either can be written down without stopping the game.
//
// A note typed at the table is one of three things:
//
//	? Who paid the assassins?          a loose thread
//	@Bram: owes us 20gp                something about an NPC (name up to the colon)
//	@Bram owes us 20gp                 the same, the name being the first word
//	The bridge is out.                 an ordinary note
//
// Whatever it is, it is also logged as a session note, with a bold lead the
// recap (worg's recap.ts) reads back: *Loose thread.* or *NPC: Name.*

// Kinds of note the table's note box makes.
const (
	QuickNote   = "note"
	QuickThread = "thread"
	QuickNpc    = "npc"
)

// The bold leads a thread or an NPC note is logged under in the session.
const (
	ThreadLead = "*Loose thread.* "
	NpcLead    = "*NPC: "
)

// ParseQuickNote reads what kind of note a line typed at the table is, the NPC
// it is about, and the text left once the sigil and name are taken off.
func ParseQuickNote(text string) (kind, npc, rest string) {
	t := strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(t, "?"):
		return QuickThread, "", strings.TrimSpace(strings.TrimLeft(t, "?"))
	case strings.HasPrefix(t, "@"):
		t = strings.TrimPrefix(t, "@")
		first, more, _ := strings.Cut(t, "\n")
		if name, after, ok := strings.Cut(first, ":"); ok && strings.TrimSpace(name) != "" {
			return QuickNpc, strings.TrimSpace(name), strings.TrimSpace(after + nl(more))
		}
		name, after, _ := strings.Cut(first, " ")
		return QuickNpc, strings.TrimSpace(name), strings.TrimSpace(after + nl(more))
	}
	return QuickNote, "", t
}

func nl(more string) string {
	if more == "" {
		return ""
	}
	return "\n" + more
}

// ThreadNote is the session note a loose thread is logged as.
func ThreadNote(text string) string {
	return ThreadLead + strings.TrimSpace(text)
}

// NpcNote is the session note something said about an NPC is logged as.
func NpcNote(name, text string) string {
	name = strings.NewReplacer("*", "", "\n", " ").Replace(strings.TrimSpace(name))
	text = strings.TrimSpace(text)
	if text == "" {
		text = "First met."
	}
	return NpcLead + name + ".* " + text
}

// ----------------------------------------------------------------------------
// Dated log lines: the history kept in a thread's or an NPC's body.
//
//	- [2026-12-06 Sun 19:32] Owes the party 20gp. ([[file:2026_12_06_x.org][6 Dec]])
//
// The trailing link names the session it was said in, when it was said at the
// table; the link is relative to the file the line is in.
// ----------------------------------------------------------------------------

// LogEntry is one dated line of an NPC's or a thread's history.
type LogEntry struct {
	Date    string `json:"date"`  // YYYY-MM-DD
	Stamp   string `json:"stamp"` // the whole [..] as written
	Text    string `json:"text"`
	Session string `json:"session,omitempty"` // the session id it was said in
}

var (
	logEntryRe   = regexp.MustCompile(`^\s*- \[(\d{4}-\d\d-\d\d)([^\]]*)\]\s*(.*?)\s*$`)
	logSessionRe = regexp.MustCompile(`\s*\(\[\[file:([^\]]+?\.org)\](?:\[[^\]]*\])?\]\)\s*$`)
	fieldLineRe  = regexp.MustCompile(`^\s*- ([^:\[\]]+?) :: (.*?)\s*$`)
)

// OrgStamp is an inactive org time stamp for a moment.
func OrgStamp(t time.Time) string {
	return t.Format("[2006-01-02 Mon 15:04]")
}

// LogLine writes one history line. link is the session file, relative to the
// file the line goes into, or empty.
func LogLine(at time.Time, text, link, label string) string {
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "\n", " ")), " ")
	out := "- " + OrgStamp(at) + " " + text
	if link != "" {
		out += " ([[file:" + link + "][" + label + "]])"
	}
	return out
}

// ParseLogLine reads a history line, or reports it is not one.
func ParseLogLine(line string) (LogEntry, bool) {
	m := logEntryRe.FindStringSubmatch(line)
	if m == nil {
		return LogEntry{}, false
	}
	e := LogEntry{Date: m[1], Stamp: "[" + m[1] + m[2] + "]", Text: m[3]}
	if s := logSessionRe.FindStringSubmatch(e.Text); s != nil {
		e.Session = strings.TrimSuffix(path.Base(s[1]), ".org")
		e.Text = strings.TrimSpace(e.Text[:len(e.Text)-len(s[0])])
	}
	return e, true
}

// ParseFieldLine reads a "- Label :: value" line, the way the random
// generator writes an NPC's particulars.
func ParseFieldLine(line string) (string, string, bool) {
	m := fieldLineRe.FindStringSubmatch(line)
	if m == nil {
		return "", "", false
	}
	return strings.TrimSpace(m[1]), m[2], true
}

// SessionLabel is how a history line names its session: "6 Dec".
func SessionLabel(id string) string {
	if d := DateFromSessionId(id); d != "" {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			return t.Format("2 Jan")
		}
	}
	return id
}

// ----------------------------------------------------------------------------
// Finding an NPC by the name typed for them.
// ----------------------------------------------------------------------------

// MatchName picks the name that best answers what was typed: the whole name,
// then a name it starts, then one whose words each start with a typed word
// ("bra ash" for Bram Ashgrove), then one that merely contains it. Earlier
// names win ties, so callers list the most recently seen first. -1 is none.
func MatchName(names []string, typed string) int {
	q := strings.ToLower(strings.TrimSpace(typed))
	if q == "" {
		return -1
	}
	qw := strings.Fields(q)
	best, at := 0, -1
	for i, n := range names {
		l := strings.ToLower(strings.TrimSpace(n))
		score := 0
		switch {
		case l == q:
			score = 4
		case strings.HasPrefix(l, q):
			score = 3
		case wordsStart(strings.Fields(l), qw):
			score = 2
		case strings.Contains(l, q):
			score = 1
		}
		if score > best {
			best, at = score, i
		}
	}
	return at
}

func wordsStart(words, typed []string) bool {
	if len(typed) == 0 {
		return false
	}
	for _, t := range typed {
		ok := false
		for _, w := range words {
			if strings.HasPrefix(strings.Trim(w, "\"'(),."), t) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// ----------------------------------------------------------------------------
// The session's own sections for prep: loose threads raised in it, and the
// recap written of it.
// ----------------------------------------------------------------------------

// Sections of a session file written by prep.
const (
	SessionThreadsHeading = "Loose threads"
	SessionRecapHeading   = "Recap"
)

// AddSessionThread files a loose thread under the session's "* Loose
// threads", making the section at the end of the file when it is missing.
// keyword is the TODO state it opens in.
func AddSessionThread(text, keyword, title string, at time.Time) string {
	lines := trimTrailingBlanks(splitLines(text))
	block := ThreadLines(2, keyword, title, at)
	start, end := findSection(lines, SessionThreadsHeading)
	if start < 0 {
		out := append(lines, "", "* "+SessionThreadsHeading)
		out = append(out, block...)
		return strings.Join(out, "\n") + "\n"
	}
	body := trimTrailingBlanks(lines[start:end])
	out := append([]string{}, lines[:start]...)
	out = append(out, body...)
	out = append(out, block...)
	if end < len(lines) {
		out = append(out, "")
		out = append(out, lines[end:]...)
	}
	return strings.Join(out, "\n") + "\n"
}

// ThreadLines is a new loose thread's heading at a level.
func ThreadLines(level int, keyword, title string, at time.Time) []string {
	title = strings.Join(strings.Fields(strings.ReplaceAll(title, "\n", " ")), " ")
	head := strings.Repeat("*", level) + " "
	if keyword != "" {
		head += keyword + " "
	}
	return []string{
		head + title + "  :thread:",
		":PROPERTIES:",
		":OPENED:   " + OrgStamp(at),
		":END:",
	}
}

// SetSessionRecap writes (or with an empty recap, takes away) the session's
// "* Recap" section, leaving the rest of the file as it was.
func SetSessionRecap(text, recap string) string {
	lines := trimTrailingBlanks(splitLines(text))
	body := []string{}
	for _, l := range splitLines(strings.TrimSpace(recap)) {
		if lvl, title := headingOf(l); lvl > 0 {
			l = strings.Repeat("*", lvl+1) + " " + title
		}
		body = append(body, strings.TrimRight(l, " \t"))
	}
	start, end := findSection(lines, SessionRecapHeading)
	if start < 0 {
		if strings.TrimSpace(recap) == "" {
			return text
		}
		out := append(lines, "", "* "+SessionRecapHeading)
		out = append(out, body...)
		return strings.Join(out, "\n") + "\n"
	}
	out := append([]string{}, lines[:start-1]...)
	if strings.TrimSpace(recap) != "" {
		out = append(out, lines[start-1])
		out = append(out, body...)
		if end < len(lines) {
			out = append(out, "")
		}
	} else {
		out = trimTrailingBlanks(out)
		if end < len(lines) {
			out = append(out, "")
		}
	}
	out = append(out, lines[end:]...)
	return strings.Join(trimTrailingBlanks(out), "\n") + "\n"
}

// SessionRecap reads the session's recap back.
func SessionRecap(text string) string {
	lines := splitLines(text)
	start, end := findSection(lines, SessionRecapHeading)
	if start < 0 {
		return ""
	}
	return strings.TrimSpace(strings.Join(lines[start:end], "\n"))
}
