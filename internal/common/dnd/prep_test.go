package dnd

import (
	"strings"
	"testing"
	"time"
)

func TestParseQuickNote(t *testing.T) {
	cases := []struct{ in, kind, npc, rest string }{
		{"The bridge is out.", QuickNote, "", "The bridge is out."},
		{"? Who paid the assassins?", QuickThread, "", "Who paid the assassins?"},
		{"??who", QuickThread, "", "who"},
		{"@Bram: owes us 20gp", QuickNpc, "Bram", "owes us 20gp"},
		{"@Bram Ashgrove: owes us", QuickNpc, "Bram Ashgrove", "owes us"},
		{"@Bram owes us 20gp", QuickNpc, "Bram", "owes us 20gp"},
		{"@Bram", QuickNpc, "Bram", ""},
		{"@Bram: lies\nabout the ring", QuickNpc, "Bram", "lies\nabout the ring"},
		{"  ?  spaced  ", QuickThread, "", "spaced"},
	}
	for _, c := range cases {
		k, n, r := ParseQuickNote(c.in)
		if k != c.kind || n != c.npc || r != c.rest {
			t.Errorf("%q: got %q %q %q, want %q %q %q", c.in, k, n, r, c.kind, c.npc, c.rest)
		}
	}
}

func TestNoteLeads(t *testing.T) {
	if got := ThreadNote(" Who? "); got != "*Loose thread.* Who?" {
		t.Errorf("thread note %q", got)
	}
	if got := NpcNote("Bram *the* Bold", ""); got != "*NPC: Bram the Bold.* First met." {
		t.Errorf("npc note %q", got)
	}
}

func TestLogLineRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 6, 19, 32, 0, 0, time.UTC)
	line := LogLine(at, "Owes the party\n20gp.", "2026_12_06_salt.org", "6 Dec")
	if line != "- [2026-12-06 Sun 19:32] Owes the party 20gp. ([[file:2026_12_06_salt.org][6 Dec]])" {
		t.Fatalf("line %q", line)
	}
	e, ok := ParseLogLine("  " + line)
	if !ok || e.Date != "2026-12-06" || e.Text != "Owes the party 20gp." || e.Session != "2026_12_06_salt" || e.Stamp != "[2026-12-06 Sun 19:32]" {
		t.Fatalf("parsed %+v", e)
	}
	e, ok = ParseLogLine("- [2026-01-02] plain")
	if !ok || e.Session != "" || e.Text != "plain" {
		t.Fatalf("plain %+v", e)
	}
	if _, ok := ParseLogLine("- Race :: dwarf"); ok {
		t.Fatal("a field is not a log line")
	}
	if l, v, ok := ParseFieldLine("- Occupation :: smith"); !ok || l != "Occupation" || v != "smith" {
		t.Fatalf("field %q %q", l, v)
	}
	if got := SessionLabel("2026_12_06_salt"); got != "6 Dec" {
		t.Fatalf("label %q", got)
	}
}

func TestMatchName(t *testing.T) {
	names := []string{"Bram Ashgrove", "Brother Abram", "Sela Brambleby", "Bram"}
	cases := map[string]int{
		"bram":    3, // the whole name
		"Bram A":  0, // starts it
		"bro ab":  1, // each word starts one
		"brambl":  2, // starts a word
		"grove":   0, // contains
		"nobody":  -1,
		"":        -1,
		"ASHGROV": 0,
	}
	for q, want := range cases {
		if got := MatchName(names, q); got != want {
			t.Errorf("%q: got %d want %d", q, got, want)
		}
	}
}

func TestSessionThreadsAndRecap(t *testing.T) {
	at := time.Date(2026, 12, 6, 19, 32, 0, 0, time.UTC)
	text := "#+TITLE: Salt\n\n* Notes\n** 19:00\n   Hello\n\n* Rolls\n#+NAME: rolls\n"
	out := AddSessionThread(text, "TODO", "Who paid?", at)
	if !strings.Contains(out, "* Loose threads\n** TODO Who paid?  :thread:\n:PROPERTIES:\n:OPENED:   [2026-12-06 Sun 19:32]\n:END:\n") {
		t.Fatalf("first thread:\n%s", out)
	}
	out = AddSessionThread(out, "TODO", "Second", at)
	if strings.Count(out, "* Loose threads") != 1 || !strings.Contains(out, ":END:\n** TODO Second  :thread:") {
		t.Fatalf("second thread:\n%s", out)
	}
	// Notes still read as they did.
	if n := ParseNotes(out); len(n) != 1 || n[0].Text != "Hello" {
		t.Fatalf("notes %+v", n)
	}
	out = SetSessionRecap(out, "Previously...\n* A heading")
	if SessionRecap(out) != "Previously...\n** A heading" {
		t.Fatalf("recap %q", SessionRecap(out))
	}
	again := SetSessionRecap(out, "Shorter.")
	if SessionRecap(again) != "Shorter." || strings.Count(again, "* Recap") != 1 {
		t.Fatalf("replaced:\n%s", again)
	}
	gone := SetSessionRecap(again, "")
	if strings.Contains(gone, "Recap") || !strings.Contains(gone, "** TODO Second") {
		t.Fatalf("removed:\n%s", gone)
	}
	// A recap in the middle of the file keeps what follows it.
	mid := SetSessionRecap("* Recap\nold\n\n* Notes\n** 19:00\n   Hi\n", "new")
	if mid != "* Recap\nnew\n\n* Notes\n** 19:00\n   Hi\n" {
		t.Fatalf("middle:\n%q", mid)
	}
	d := SessionDetailFromText("2026_12_06", "f", again)
	if d.Recap != "Shorter." {
		t.Fatalf("detail recap %q", d.Recap)
	}
}
