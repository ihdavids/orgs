package randgen

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)


// Every theme and every kind of person, many seeds: every token answered, every
// part there, no verb that disagrees with "they", nothing org would read as
// a heading.
func TestNpcStoriesReadWell(t *testing.T) {
	rs := srd(t)
	bad := regexp.MustCompile(`\{|\}|  |\b(they|They) (is|was|has|does|knows|needs|keeps)\b|\b(she|he|She|He) (are|were|have)\b|\ba ([aeiou])`)
	seen := map[string]bool{}
	for _, th := range append([]string{"any"}, themeIds()...) {
		for _, g := range []string{"woman", "man", "person"} {
			for seed := uint64(1); seed <= 40; seed++ {
				res, err := Generate(rs, Request{Type: "npcstory", Seed: seed, Options: map[string]string{"theme": th, "gender": g}})
				if err != nil || len(res.Items) != 1 {
					t.Fatalf("%s %s %d: %v", th, g, seed, err)
				}
				it := res.Items[0]
				if it.Seed == 0 || it.Title == "" {
					t.Errorf("no seed or name: %+v", it)
				}
				for _, part := range []string{"Look", "Backstory", "Right now", "Wants", "Quirk", "Voice", "Secret"} {
					v := storyField(it.Body, part)
					if v == "" {
						t.Errorf("%s %s %d: no %s in\n%s", th, g, seed, part, it.Body)
					}
					if m := bad.FindString(v); m != "" {
						t.Errorf("%s %s %d %s: %q in %q", th, g, seed, part, m, v)
					}
					seen[v] = true
				}
				if strings.Contains(it.Body, "\n*") || strings.HasPrefix(it.Body, "*") {
					t.Errorf("a line of stars:\n%s", it.Body)
				}
			}
		}
	}
	// Variety: 39 runs × 7 parts × 3 people; nearly all different.
	if len(seen) < 1500 {
		t.Errorf("only %d different lines", len(seen))
	}
}

func themeIds() []string {
	var out []string
	for _, th := range storyThemes {
		out = append(out, th.id)
	}
	return out
}

// A part rolled again moves only that part; the cast stays.
func TestNpcStoryPartsRollAlone(t *testing.T) {
	rs := srd(t)
	first, _ := Generate(rs, Request{Type: "npcstory", Seed: 7, Options: map[string]string{"theme": "harbour"}})
	a := first.Items[0]
	seed := strconv.FormatUint(a.Seed, 10)
	again, _ := Generate(rs, Request{Type: "npcstory", Seed: 99, Options: map[string]string{"theme": "harbour", "npcseed": seed}})
	if again.Items[0].Body != a.Body || again.Items[0].Title != a.Title {
		t.Fatalf("the same npcseed should be the same character:\n%s\n%s", a.Body, again.Items[0].Body)
	}
	moved := 0
	for v := 1; v <= 5; v++ {
		b, _ := Generate(rs, Request{Type: "npcstory", Options: map[string]string{"theme": "harbour", "npcseed": seed, "vary.secret": strconv.Itoa(v)}})
		it := b.Items[0]
		for _, part := range []string{"Backstory", "Right now", "Quirk", "Voice", "Look", "Wants", "Home"} {
			if storyField(it.Body, part) != storyField(a.Body, part) {
				t.Errorf("rolling the secret moved %s", part)
			}
		}
		if it.Title != a.Title {
			t.Errorf("rolling the secret renamed them")
		}
		if storyField(it.Body, "Secret") != storyField(a.Body, "Secret") {
			moved++
		}
	}
	if moved < 3 {
		t.Errorf("the secret hardly moves: %d of 5", moved)
	}
	n, _ := Generate(rs, Request{Type: "npcstory", Options: map[string]string{"theme": "harbour", "npcseed": seed, "vary.name": "3"}})
	if n.Items[0].Title == a.Title || storyField(n.Items[0].Body, "Backstory") == "" {
		t.Errorf("a new name should be a new name: %s", n.Items[0].Title)
	}
}
