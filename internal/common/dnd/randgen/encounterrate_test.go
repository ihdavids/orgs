package randgen

import "testing"

// The same cases are in worg's encounter.test.ts: the encounter builder rates
// a fight in the browser, as it is built, and must agree with the generator.
func TestEncounterRatingVector(t *testing.T) {
	cases := []struct {
		party, level int
		xp           []int // one entry per monster
		raw, adj     int
		rating       string
	}{
		{4, 3, []int{50, 50, 50, 50}, 200, 400, "easy"},
		{2, 1, []int{450}, 450, 675, "deadly"},
		{6, 5, []int{1100, 1100}, 2200, 2200, "easy"},
		{4, 10, []int{200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}, 3000, 12000, "deadly"},
		{1, 1, []int{10}, 10, 15, "trivial"},
		{7, 1, []int{25}, 25, 12, "trivial"},
		{5, 8, []int{3900, 450, 450}, 4800, 9600, "hard"},
		{3, 20, []int{33000}, 33000, 33000, "hard"},
	}
	for _, c := range cases {
		var gs []group
		for _, x := range c.xp {
			gs = append(gs, group{&Monster{XP: x}, 1})
		}
		raw, adj := adjusted(gs, c.party)
		got := rate(adj, c.party, c.level)
		if raw != c.raw || adj != c.adj || got != c.rating {
			t.Errorf("party %d level %d %v: got %d/%d %s, want %d/%d %s", c.party, c.level, c.xp, raw, adj, got, c.raw, c.adj, c.rating)
		}
	}
}
