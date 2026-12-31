package orgs

import (
	"strings"

	dndplug "github.com/ihdavids/orgs/internal/app/orgs/plugs/dnd"
	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// A D&D sheet, as every game's tools see a character (sheetSummary).
func init() {
	addSheetReader(ttrpg.DnD5e, func(file, data string) (sheetSummary, bool) {
		if !strings.Contains(data, "DND_CLASSES") {
			return sheetSummary{}, false
		}
		c, rs, err := dndplug.ParseCharacter(data)
		if err != nil {
			return sheetSummary{}, false
		}
		s := dnd.Compute(c, rs)
		return sheetSummary{
			Game: ttrpg.DnD5e, Name: s.Name, Player: s.Player, Level: s.Level,
			Ancestry: s.RaceName, Class: s.ClassLine, Background: s.Background,
			HP: s.HPMax, HPCurrent: s.HPCurrent, Defense: s.AC, Init: s.Initiative,
			Passive: s.PassivePerception, Health: dnd.HealthLevel(s.HPPercent),
		}, true
	})
}
