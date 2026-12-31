package ttrpg

import "testing"

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"D&D": DnD5e, "dnd": DnD5e, "5e": DnD5e, "Dungeons and Dragons": DnD5e,
		"Daggerheart": Daggerheart, "DH": Daggerheart,
		"Pathfinder 2e": PF2e, "pathfinder 2nd edition": PF2e, "PF2": PF2e,
		"Cosmere RPG": Cosmere, "Stormlight": Cosmere, "Mistborn": Cosmere,
		"": "", "gurps": "",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEverySystemIsWhole(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range All() {
		if seen[s.Id] {
			t.Errorf("%s twice", s.Id)
		}
		seen[s.Id] = true
		if Normalize(s.Id) != s.Id {
			t.Errorf("%s does not read as itself", s.Id)
		}
		if s.Name == "" || s.Short == "" || s.Notice == "" || len(s.Conditions) == 0 || len(s.Stats) == 0 || len(s.Coins) == 0 {
			t.Errorf("%s is missing something: %+v", s.Id, s)
		}
		switch s.Turns {
		case "initiative", "spotlight", "phases", "ranks", "skill", "clocks":
		default:
			t.Errorf("%s: turns %q", s.Id, s.Turns)
		}
	}
	if Of("nonsense").Id != Default {
		t.Errorf("an unknown game is not the default")
	}
}

func TestSettings(t *testing.T) {
	for in, want := range map[string]string{"Mistborn": "mistborn", "stormlight": "stormlight", "cosmere": "", "dnd": ""} {
		if got := SettingOf(in); got != want {
			t.Errorf("SettingOf(%q) = %q, want %q", in, got, want)
		}
	}
	c := Of(Cosmere)
	if c.SettingFor("mistborn").Money != "bx" || c.SettingFor("").Id != "stormlight" || c.SettingFor("Scadrial").Id != "mistborn" {
		t.Errorf("settings: %+v", c.Settings)
	}
	if Of(PF2e).SettingFor("x").Id != "" {
		t.Errorf("a game with one world has no settings")
	}
}
