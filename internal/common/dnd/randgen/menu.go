package randgen

// The menu, in the order it is shown. One init rather than one per file so
// that the order is written down somewhere instead of following file names.
func init() {
	party := Field{Id: "party", Label: "Party size", Kind: "number", Default: "4", Min: 1, Max: 12}
	level := Field{Id: "level", Label: "Party level", Kind: "select", Choices: levelChoices(), Default: "1"}
	race := Field{Id: "race", Label: "Race", Kind: "select", Default: "any"}

	register(Info{
		Id: "encounter", Name: "Encounters", Group: "Combat", Count: 3,
		Summary: "Monsters balanced against the party's XP budget.",
		Fields: []Field{party, level,
			{Id: "difficulty", Label: "Difficulty", Kind: "select", Default: "any",
				Choices: choices("any=Any difficulty", "easy", "medium", "hard", "deadly")},
			{Id: "environment", Label: "Environment", Kind: "select", Default: "any", Choices: environmentChoices()},
		},
	}, runEncounter)
	register(Info{
		Id: "trap", Name: "Traps", Group: "Combat", Count: 3,
		Summary: "A trigger, an effect, and the numbers to run it.",
		Fields: []Field{level,
			{Id: "danger", Label: "Danger", Kind: "select", Default: "any",
				Choices: choices("any=Any danger", "setback", "dangerous", "deadly")},
			{Id: "kind", Label: "Kind", Kind: "select", Default: "any",
				Choices: choices("any=Mechanical or magical", "mechanical", "magical")},
		},
	}, runTrap)

	cr := Field{Id: "cr", Label: "Challenge", Kind: "select", Default: "0-4",
		Choices: choices("0-4=Challenge 0-4", "5-10=Challenge 5-10", "11-16=Challenge 11-16", "17+=Challenge 17+")}
	register(Info{
		Id: "treasure", Name: "Treasure", Group: "Treasure", Count: 3,
		Summary: "A purse or a hoard, by the challenge of whoever owned it.",
		Fields: []Field{cr,
			{Id: "kind", Label: "Kind", Kind: "select", Default: "individual",
				Choices: choices("individual=Individual treasure", "hoard=Treasure hoard")},
		},
	}, runTreasure)
	register(Info{
		Id: "loot", Name: "Loot", Group: "Treasure", Count: 1,
		Summary: "By challenge rating: coins, gear, valuables, magic, and a chance of something cursed, special or silly.",
		Fields: []Field{
			{Id: "cr", Label: "Challenge", Kind: "number", Default: "3", Min: 0, Max: 30},
			{Id: "kind", Label: "Kind", Kind: "select", Default: "individual",
				Choices: choices("individual=On a body", "hoard=A hoard")},
			{Id: "odd", Label: "Odd chance %", Kind: "number", Default: "10", Min: 0, Max: 100}},
	}, runLoot)
	register(Info{
		Id: "magicitem", Name: "Magic Items", Group: "Treasure",
		Summary: "From the loaded ruleset, homebrew included.",
		Fields: []Field{
			{Id: "rarity", Label: "Rarity", Kind: "select", Default: "any",
				Choices: choices("any=Any rarity", "common", "uncommon", "rare", "very rare", "legendary")},
			{Id: "kind", Label: "Kind", Kind: "select", Default: "any",
				Choices: choices("any=Any kind", "armor", "weapon", "potion", "ring", "rod", "scroll", "staff", "wand", "wondrous")},
		},
	}, runMagicItem)
	register(Info{
		Id: "gem", Name: "Gems", Group: "Treasure",
		Fields: []Field{{Id: "value", Label: "Value", Kind: "select", Default: "0",
			Choices: choices("0=Any value", "10=10 gp", "50=50 gp", "100=100 gp", "500=500 gp", "1000=1,000 gp", "5000=5,000 gp")}},
	}, runGems)
	register(Info{
		Id: "art", Name: "Art Objects", Group: "Treasure",
		Fields: []Field{{Id: "value", Label: "Value", Kind: "select", Default: "0",
			Choices: choices("0=Any value", "25=25 gp", "250=250 gp", "750=750 gp", "2500=2,500 gp", "7500=7,500 gp")}},
	}, runArt)
	register(Info{
		Id: "spellbook", Name: "Spellbook", Group: "Treasure", Count: 1,
		Summary: "A caster's book, from the ruleset's spell lists.",
		Fields: []Field{
			{Id: "level", Label: "Caster level", Kind: "select", Choices: levelChoices(), Default: "5"},
			{Id: "class", Label: "Class", Kind: "select", Default: "wizard",
				Choices: choices("wizard", "sorcerer", "warlock", "bard", "cleric", "druid", "paladin", "ranger")},
		},
	}, runSpellbook)

	register(Info{
		Id: "npc", Name: "NPCs", Group: "People", Count: 3,
		Summary: "Someone to meet: looks, voice, wants and secrets.",
		Fields: []Field{race,
			{Id: "occupation", Label: "Occupation", Kind: "select", Default: "any",
				Choices: choices("any=Any occupation", "commoner", "craft=Crafter", "merchant", "martial=Fighter", "learned=Scholar", "religious", "criminal", "noble", "wanderer")},
		},
	}, runNpc)
	register(Info{
		Id: "name", Name: "Names", Group: "People", Count: 10,
		Fields: []Field{race},
	}, runNames)
	register(Info{
		Id: "tavern", Name: "Taverns", Group: "People", Count: 2,
		Summary: "Somewhere to drink, with a keeper and two rumours.",
	}, runTavern)
	theme := Field{Id: "theme", Label: "Theme", Kind: "select", Default: "any", Choices: storyThemeChoices()}
	register(Info{
		Id: "npcstory", Name: "NPCs with a story", Group: "People", Count: 1,
		Summary: "Someone with a past, a present trouble, a quirk, a voice and a secret.",
		Fields: []Field{theme, race,
			{Id: "gender", Label: "Who", Kind: "select", Default: "any",
				Choices: choices("any=Anyone", "woman=A woman", "man=A man", "person=Neither (they)")}},
	}, runNpcStory)
	register(Info{
		Id: "tavernstory", Name: "Taverns with people in them", Group: "People", Count: 1,
		Summary: "A tavern, its bartender and patrons with stories, gossip true and false, and what is going wrong today.",
		Fields: []Field{theme,
			{Id: "quality", Label: "Quality", Kind: "select", Default: "any",
				Choices: choices("any=Any quality", "squalid", "poor", "modest", "comfortable", "wealthy")},
			{Id: "patrons", Label: "Patrons", Kind: "number", Default: "6", Min: 2, Max: 12},
			{Id: "npcs", Label: "With stories", Kind: "number", Default: "2", Min: 0, Max: 5}},
	}, runTavernStory)
	register(Info{
		Id: "rumour", Name: "Rumour mill", Group: "Story", Count: 6,
		Summary: "Rumours as heard, each true, false or dangerously half-true, with what is really so.",
		Fields: []Field{theme,
			{Id: "truth", Label: "Truth", Kind: "select", Default: "any",
				Choices: choices("any=True, false or half", "true=Only true", "false=Only false", "half=Only half-true")}},
	}, runRumour)

	register(Info{Id: "hook", Name: "Adventure Hooks", Group: "Story", Count: 3}, runHook)
	register(Info{Id: "trinket", Name: "Trinkets", Group: "Oddities", Count: 6}, listGen("trinket", trinkets))
	register(Info{Id: "wildsurge", Name: "Wild Magic Surges", Group: "Oddities", Count: 3}, runSurge)
	register(Info{Id: "carousing", Name: "Carousing Events", Group: "Downtime", Count: 3}, runCarousing)
}
