package daggerheart

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

// Loot, the way the SRD rolls it: pick a rarity, roll its number of d12s,
// add them and read the table. Items and consumables have a table each
// (rolls 1 to 60); gold comes in handfuls, bags and chests.

// Rarities and their dice: the lower count for the plainer find of the
// rarity, the higher for the better one.
var Rarities = []struct {
	Id       string
	Name     string
	Low, Hi  int
	Where    string
	GoldMost string
}{
	{"common", "Common", 1, 2, "found at an abandoned camp or readily available at a local shop", "handful"},
	{"uncommon", "Uncommon", 2, 3, "in limited supply in a shop, kept in a protected place in a camp, or a job's reward", "handful"},
	{"rare", "Rare", 3, 4, "under lock and key, the sole reward for a job, or among a powerful NPC's possessions", "bag"},
	{"legendary", "Legendary", 4, 5, "the only one of its kind, the reward for a deadly job, or a powerful adversary's most guarded treasure", "chest"},
}

type LootFind struct {
	Id     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"` // loot (an item), consumable
	Text   string `json:"text"`
	Roll   int    `json:"roll"`
	Dice   []int  `json:"dice"`
	Rarity string `json:"rarity"`
}

type Loot struct {
	Rarity string     `json:"rarity"`
	Where  string     `json:"where"`
	Gold   string     `json:"gold,omitempty"` // "2 handfuls", "a bag"
	Finds  []LootFind `json:"finds"`
}

// RollLoot rolls n finds of a rarity: kind is "items", "consumables" or
// "both" (each find a coin toss between the tables), and gold adds a purse
// sized by the rarity.
func (r *Rules) RollLoot(rng *rand.Rand, rarity, kind string, n int, gold bool) (Loot, error) {
	ri := -1
	for i, x := range Rarities {
		if x.Id == strings.ToLower(rarity) {
			ri = i
		}
	}
	if ri < 0 {
		return Loot{}, fmt.Errorf("rarity is common, uncommon, rare or legendary")
	}
	if n < 0 || n > 12 {
		return Loot{}, fmt.Errorf("between 0 and 12 finds")
	}
	ra := Rarities[ri]
	out := Loot{Rarity: ra.Name, Where: ra.Where, Finds: []LootFind{}}
	for i := 0; i < n; i++ {
		k := "loot"
		switch kind {
		case "consumables":
			k = "consumable"
		case "items":
		default:
			if rng.IntN(2) == 0 {
				k = "consumable"
			}
		}
		dice := make([]int, ra.Low+rng.IntN(ra.Hi-ra.Low+1))
		sum := 0
		for j := range dice {
			dice[j] = 1 + rng.IntN(12)
			sum += dice[j]
		}
		it := r.lootAt(k, sum)
		if it == nil {
			continue
		}
		out.Finds = append(out.Finds, LootFind{Id: it.Id, Name: it.Name, Kind: it.Kind, Text: it.Text, Roll: sum, Dice: dice, Rarity: ra.Name})
	}
	if gold {
		out.Gold = goldPurse(rng, ri)
	}
	return out, nil
}

// lootAt is the core table's entry for a roll, else any set's.
func (r *Rules) lootAt(kind string, roll int) *Item {
	var other *Item
	for _, it := range r.Items {
		if it.Kind != kind || it.Roll != roll {
			continue
		}
		if it.Source == "" {
			return it
		}
		if other == nil {
			other = it
		}
	}
	return other
}

// goldPurse: ten handfuls make a bag and ten bags a chest.
func goldPurse(rng *rand.Rand, rarity int) string {
	switch rarity {
	case 0:
		return plural(1+rng.IntN(2), "handful") + " of gold"
	case 1:
		return plural(2+rng.IntN(4), "handful") + " of gold"
	case 2:
		if rng.IntN(2) == 0 {
			return "a bag of gold"
		}
		return "a bag and " + plural(1+rng.IntN(5), "handful") + " of gold"
	}
	if rng.IntN(3) == 0 {
		return "a chest of gold"
	}
	return plural(2+rng.IntN(4), "bag") + " of gold"
}
