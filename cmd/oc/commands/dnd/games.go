package dnd

import (
	"encoding/json"
	"fmt"

	"github.com/ihdavids/orgs/cmd/oc/commands"
	"github.com/ihdavids/orgs/internal/common/daggerheart"
	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/pf2e"
)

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
func (self *Dnd) runRandomGame(core *commands.Core) {
	p, err := post[dnd.NewSessionRequest, dnd.Prompt](core, "dnd/session", &dnd.NewSessionRequest{
		Game: self.Game, Name: self.Name, Player: self.Player, Level: self.Level, Random: true})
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
