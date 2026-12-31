package rpg

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	survey "gopkg.in/AlecAivazis/survey.v1"

	"github.com/ihdavids/orgs/cmd/oc/commands"
	"github.com/ihdavids/orgs/internal/common/bitd"
	"github.com/ihdavids/orgs/internal/common/brp"
	"github.com/ihdavids/orgs/internal/common/cosmere"
	"github.com/ihdavids/orgs/internal/common/fate"
	"github.com/ihdavids/orgs/internal/common/daggerheart"
	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/pf2e"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// normGame turns -game into a game id ("dnd" for D&D, whose rules -ruleset
// picks) and a word naming a setting (mistborn) into the game and -setting.
func (self *Rpg) normGame() bool {
	word := self.Game
	if word == "" {
		word = "dnd"
	}
	g := ttrpg.Normalize(word)
	if g == "" {
		fmt.Fprintf(os.Stderr, "%sno game called %q: orgs rpg games lists them%s\n", cRed, word, cReset)
		return false
	}
	if st := ttrpg.SettingOf(word); st != "" && self.Setting == "" {
		self.Setting = st
	}
	if g == ttrpg.Blades && self.Setting != "" {
		// Blades in the Dark has no worlds: -setting says what to build.
		switch strings.ToLower(self.Setting) {
		case "crew", "character":
			self.Setting = strings.ToLower(self.Setting)
			self.Game = g
			return true
		}
		fmt.Fprintf(os.Stderr, "%s-setting for blades in the dark is crew or character%s\n", cRed, cReset)
		return false
	}
	if self.Setting != "" {
		st := ttrpg.SettingOf(self.Setting)
		if st == "" {
			fmt.Fprintf(os.Stderr, "%s%s has no setting called %q%s\n", cRed, ttrpg.Of(g).Name, self.Setting, cReset)
			return false
		}
		self.Setting = st
	}
	self.Game = g
	if g == ttrpg.DnD5e {
		self.Game = "dnd"
	}
	return true
}

// runGames lists the games, and each one's settings.
func (self *Rpg) runGames(core *commands.Core) {
	res := get[struct {
		Default string         `json:"default"`
		Systems []ttrpg.System `json:"systems"`
	}](core, "ttrpg/systems", map[string]string{})
	if len(res.Systems) == 0 {
		res.Systems = ttrpg.All()
	}
	if commands.Render(res.Systems, nil) {
		return
	}
	for _, s := range res.Systems {
		mark := ""
		if !s.Ready {
			mark = cDim + " (campaigns only: no character builder yet)" + cReset
		}
		fmt.Printf("%s %s%-26s%s %s-game %s%s%s\n", s.Icon, cBold, s.Name, cReset, cDim, s.Id, cReset, mark)
		if s.Tagline != "" {
			fmt.Printf("     %s\n", s.Tagline)
		}
		for _, st := range s.Settings {
			fmt.Printf("     %s·%s %-12s %s (-game %s)\n", cDim, cReset, st.Name, st.Tagline, st.Id)
		}
	}
}

// runGameList answers list and info for a game other than D&D, from its
// /ttrpg/<game>/<kind> endpoint.
func (self *Rpg) runGameList(core *commands.Core, info bool) {
	kind := self.Kind
	if kind == "" {
		switch self.Game {
		case ttrpg.Cosmere:
			kind = "paths"
		case ttrpg.BRP:
			kind = "professions"
		case ttrpg.Fate:
			kind = "skills"
		default:
			kind = "classes"
		}
	}
	params := map[string]string{"q": self.Filter}
	if self.Setting != "" {
		params["setting"] = self.Setting
	}
	if info && self.Id != "" {
		params["id"] = self.Id
	}
	res := get[struct {
		Ok     bool                     `json:"ok"`
		Items  []map[string]interface{} `json:"items"`
		Notice string                   `json:"notice"`
	}](core, "ttrpg/"+self.Game+"/"+kind, params)
	if commands.Render(res.Items, nil) {
		return
	}
	if len(res.Items) == 0 {
		fmt.Printf("nothing found for %s %q\n", self.Game, kind)
		return
	}
	str := func(m map[string]interface{}, keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k]; ok && v != nil {
				switch x := v.(type) {
				case string:
					if x != "" {
						return x
					}
				case float64:
					return strconv.FormatFloat(x, 'f', -1, 64)
				}
			}
		}
		return ""
	}
	if info {
		for _, m := range res.Items {
			if self.Id != "" && str(m, "id") != self.Id && !strings.EqualFold(str(m, "name"), self.Id) {
				continue
			}
			fmt.Printf("\n%s%s%s\n", cBold, str(m, "name", "id"), cReset)
			keys := []string{}
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if k == "name" || k == "id" {
					continue
				}
				b, _ := json.Marshal(m[k])
				v := string(b)
				if s, ok := m[k].(string); ok {
					v = s
				}
				if v == "" || v == "null" || v == "[]" || v == "{}" || v == "0" || v == "false" {
					continue
				}
				fmt.Printf("  %s%-14s%s %s\n", cDim, k, cReset, wrap(v, 92))
			}
		}
		fmt.Println()
	} else {
		fmt.Printf("%s%s%s\n\n", cBold, strings.ToUpper(kind), cReset)
		for _, m := range res.Items {
			fmt.Printf("  %s%-26s%s %s\n", cBold, str(m, "id", "name"), cReset, oneLine(str(m, "summary", "text", "misting", "role")))
		}
		fmt.Printf("\n%s%d entries. orgs rpg info -game %s -kind %s -id <id> for the whole entry.%s\n", cDim, len(res.Items), self.Game, kind, cReset)
	}
	if res.Notice != "" {
		fmt.Fprintf(os.Stderr, "%s%s%s\n", cDim, res.Notice, cReset)
	}
}

// runCosAdversary makes a Cosmere adversary: -kind soldier|brute|..., -id
// for the role (minion, rival, boss), -level for the tier, -out to keep it.
func (self *Rpg) runCosAdversary(core *commands.Core) {
	role := self.Id
	if role == "" {
		role = "rival"
	}
	req := map[string]interface{}{"setting": self.Setting, "name": self.Name, "kind": self.Kind, "role": role, "tier": max(self.Level, 1)}
	if self.Out != "" {
		req["save"] = self.Out
	}
	res, err := post[map[string]interface{}, struct {
		Ok   bool   `json:"ok"`
		Text string `json:"text"`
		Org  string `json:"org"`
		Seed int64  `json:"seed"`
	}](core, "ttrpg/cosmere/adversary", &req)
	if err != nil {
		fmt.Printf("%s%s%s\n", cRed, err, cReset)
		return
	}
	fmt.Print(res.Text)
	if self.Out != "" {
		fmt.Fprintf(os.Stderr, "%sadded to %s%s\n", cBold, self.Out, cReset)
	}
}

// askPoints shares out a budget of points over the prompt's fields
// (attributes, skill ranks), each between its bounds.
func (self *Rpg) askPoints(p *dnd.Prompt) (*dnd.Answer, bool) {
	if commands.Machine() {
		return &dnd.Answer{Random: true}, false
	}
	for {
		nums := map[string]int{}
		total := 0
		for _, f := range p.Fields {
			for {
				msg := fmt.Sprintf("%s (%d left; %d-%d)", f.Name, p.Max-total, f.Min, f.Max)
				if f.Hint != "" {
					msg += " - " + f.Hint
				}
				text := ""
				if err := survey.AskOne(&survey.Input{Message: msg + ":", Default: strconv.Itoa(min(f.Value, max(0, p.Max-total)))}, &text, nil); err != nil {
					return nil, true
				}
				text = strings.TrimSpace(text)
				if text == "<" || text == "back" {
					return &dnd.Answer{Back: true}, false
				}
				if text == "?" || text == "random" {
					return &dnd.Answer{Random: true}, false
				}
				v, err := strconv.Atoi(text)
				if err != nil || v < f.Min || v > f.Max {
					fmt.Printf("%s  a number from %d to %d (< goes back, ? rolls the step)%s\n", cRed, f.Min, f.Max, cReset)
					continue
				}
				if total+v > p.Max {
					fmt.Printf("%s  only %d left%s\n", cRed, p.Max-total, cReset)
					continue
				}
				nums[f.Id] = v
				total += v
				break
			}
		}
		if total == p.Max || p.Max == 0 {
			return &dnd.Answer{Numbers: nums}, false
		}
		fmt.Printf("%s  %d of %d spent: spend them all%s\n", cRed, total, p.Max, cReset)
	}
}

// The games other than D&D, as the dnd command meets them: a sheet that
// comes back as its game's own json, drawn by its game's package.

// gameSheetText draws another game's sheet for the terminal; "" when the
// game is D&D or the sheet does not read.
func gameSheetText(game string, sheet interface{}) string {
	if sheet == nil {
		return ""
	}
	b, err := json.Marshal(sheet)
	if err != nil || string(b) == "null" {
		return ""
	}
	switch game {
	case "daggerheart":
		var s daggerheart.Sheet
		if json.Unmarshal(b, &s) != nil || s.Name == "" {
			return ""
		}
		return daggerheart.Terminal(&s, commands.Colour())
	case "pf2e":
		var s pf2e.Sheet
		if json.Unmarshal(b, &s) != nil || s.Name == "" {
			return ""
		}
		return pf2e.Terminal(&s, commands.Colour())
	case "cosmere":
		var s cosmere.Sheet
		if json.Unmarshal(b, &s) != nil || s.Name == "" {
			return ""
		}
		return cosmere.Terminal(&s, commands.Colour())
	case "brp":
		var s brp.Sheet
		if json.Unmarshal(b, &s) != nil || s.Name == "" {
			return ""
		}
		return brp.Terminal(&s, commands.Colour())
	case "fate":
		var s fate.Sheet
		if json.Unmarshal(b, &s) != nil || s.Name == "" {
			return ""
		}
		return fate.Terminal(&s, commands.Colour())
	case "bitd":
		// A crew comes as {kind: "crew", sheet}; a scoundrel is the sheet itself.
		var wrap struct {
			Kind  string          `json:"kind"`
			Sheet json.RawMessage `json:"sheet"`
		}
		if json.Unmarshal(b, &wrap) == nil && wrap.Kind == "crew" {
			var s bitd.CrewSheet
			if json.Unmarshal(wrap.Sheet, &s) != nil || s.Name == "" {
				return ""
			}
			return bitd.CrewTerminal(&s, commands.Colour())
		}
		var s bitd.Sheet
		if json.Unmarshal(b, &s) != nil || s.Name == "" {
			return ""
		}
		return bitd.Terminal(&s, commands.Colour())
	}
	return ""
}

// fileGame is the game a sheet is for, as the server reads its file.
func fileGame(core *commands.Core, file string) string {
	res := get[struct {
		Game string `json:"game"`
	}](core, "ttrpg/context", map[string]string{"file": file})
	return res.Game
}

// runRandomGame rolls another game's character: a build with every answer
// taken for us, then saved when -out (or -file) names a file.
func (self *Rpg) runRandomGame(core *commands.Core) {
	p, err := post[dnd.NewSessionRequest, dnd.Prompt](core, "dnd/session", &dnd.NewSessionRequest{
		Game: self.Game, Setting: self.Setting, Name: self.Name, Player: self.Player, Level: self.Level, Random: true})
	if err != nil {
		fmt.Printf("%s%s%s\n", cRed, err, cReset)
		return
	}
	if !p.Done {
		fmt.Printf("%sthe build stopped at %s: %s%s\n", cRed, p.Title, p.Error, cReset)
		return
	}
	if text := gameSheetText(p.Game, p.GameSheet); text != "" {
		fmt.Print(text)
	} else {
		fmt.Print(p.SheetText)
	}
	out := self.Out
	if out == "" {
		out = self.File
	}
	if out == "" {
		return
	}
	save, err := post[dnd.SaveRequest, dnd.SaveResponse](core, "dnd/save",
		&dnd.SaveRequest{Session: p.Session, Filename: out, Overwrite: self.Force})
	if err != nil || !save.Ok {
		fmt.Printf("%ssave failed: %v %s%s\n", cRed, err, save.Msg, cReset)
		return
	}
	fmt.Printf("%s%s written%s\n", cBold, save.Filename, cReset)
	if self.Open {
		core.LaunchEditor(save.Filename, 0)
	}
}
