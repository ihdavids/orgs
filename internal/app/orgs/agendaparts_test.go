package orgs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// An answer stitched from kept parts after a save is the answer one walk of
// every file gives: same nodes, same indexes, same day order.
func TestAgendaPartsAfterEdit(t *testing.T) {
	paths := loadOrg(t, map[string]string{
		"a.org": "* TODO Alpha\nSCHEDULED: <2026-10-10 Sat 09:00>\n* TODO Alpha two\nDEADLINE: <2026-10-12 Mon>\n",
		"b.org": "* TODO Beta\nSCHEDULED: <2026-10-10 Sat>\n* Meeting <2026-10-11 Sun 10:00>\n",
		"c.org": "* TODO Gamma\nSCHEDULED: <2026-10-09 Fri 08:00>\n",
	})
	r := agendaRules{From: agDay(t, "2026-10-09"), To: agDay(t, "2026-10-15"), Today: agDay(t, agToday), WarnDays: 14}
	now := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	agendaParts.forget()
	jsonOf := func(query string) string {
		t.Helper()
		res, err := buildAgenda(query, r, now)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(res)
		return string(b)
	}
	for _, q := range []string{"", "IsTodo()"} {
		jsonOf(q) // every part kept
	}
	if err := writeLines(paths["b.org"], strings.Split("* TODO Beta moved\nSCHEDULED: <2026-10-13 Tue 07:00>\n* Meeting <2026-10-11 Sun 10:00>\n* TODO Beta new\nSCHEDULED: <2026-10-10 Sat 08:00>", "\n")); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"", "IsTodo()"} {
		stitched := jsonOf(q)
		if !strings.Contains(stitched, "Beta moved") || !strings.Contains(stitched, "Beta new") {
			t.Errorf("%q: the saved file's part was not rebuilt: %s", q, stitched)
		}
		agendaParts.forget()
		if whole := jsonOf(q); whole != stitched {
			t.Errorf("%q: stitched answer differs from one walk\nstitched %s\nwhole    %s", q, stitched, whole)
		}
	}
}

func TestAgendaQueryPerFile(t *testing.T) {
	for q, want := range map[string]bool{
		"":                                      true,
		`IsTodo() && HasTags("work")`:           true,
		`!IsArchived() && OnDate("2026 10 10")`: true,
		"HasBacklinks()":                        false,
		`IsTodo() && LinksTo("x")`:              false,
		"IsBlocked()":                           false,
		"SomethingNew()":                        false,
	} {
		if got := agendaQueryPerFile(q); got != want {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
}
