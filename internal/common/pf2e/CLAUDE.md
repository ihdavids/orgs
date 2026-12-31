# Pathfinder 2e

The second game built after D&D, on the same foundation as Daggerheart (read `internal/common/daggerheart/CLAUDE.md` first: rulesets, `gameOf`, `/ttrpg/context`, sheet readers). The game id is `pf2e`; a campaign says `#+RULESET: pf2e`.

## Data

- `data/*.json.gz` are **generated** from the Foundry VTT pf2e system's packs (ORC licence), the remaster core only: Player Core, Player Core 2, GM Core, Monster Core (and Player Core's deities). `tools/pf2e/gen_core.py` says how to sparse-clone the packs and run it (`python3 -I`). Never hand edit; change the script and run it again.
- The script turns Foundry's markup into plain text. Inline rolls go through `inline_roll` (`[[/act subsist skill=survival]]` reads "Subsist", with `dc=` "Escape (DC 32)", a `{label}` wins); a creature strike with `range.increment` is ranged and keeps the increment as `range`. A leaked `skill=` or `dc=` in a text is a gap in `inline_roll`.

## Engine (`internal/common/pf2e`)

- `rules.go` loads the data (`Load()`, cached); `types.go` the model; `character.go` `Character` → `Compute` → `Sheet` (proficiency 2×rank + level, untrained = 0; MAP −5, −4 agile; spell attack and DC; bulk; Perception is initiative).
- `builder.go`: creation and level-up as a `walker` over `dnd.Prompt`/`dnd.Answer`, replayed from the answers on every request. Random builds take the **recommended** options (`recommendFeats` stars up to eight non-archetype feats, highest level first; `pick` shuffles the starred ones with the walker's rng). `BonusFeats` (ancestral paragon, general training, natural ambition) add an extra slot that level (`bonus-feat-<lv>`); `TestBuildEveryClassToTwenty` counts them.
- `orgfile.go`: every choice is a `PF_` property; each level one `PF_LEVEL_N` line in words (`boosts=dex,con,int,wis; increase=arcana; ancestry=…`). Play state (`StateKeys`: DAMAGE, TEMP_HP, DYING, WOUNDED, DOOMED, HERO_POINTS, CONDITIONS as `frightened 1`, FOCUS_SPENT, SLOTS_USED `1:2 2:1`, PREPARED `0=shield,light; 1=fear`, COINS `8 gp 2 sp`, INVENTORY `; `-joined) is written line by line; a key outside it (CLASS) is refused.
- `rest.go`: `long` (HP back by Con × level, slots and Focus Points back, fatigue gone, doomed and drained down one; wounded clears once at full HP), `refocus` (one Focus Point), `treat` (Treat Wounds rolled against a DC of 15/20/30/40), `session` (a Hero Point back, up to 1).
- `gm.go`: creature XP by level difference (10–160), threat budgets 40/60/80/120/160 with 10/20/20/30/40 per character over or under four, elite (+1 level, +2 at ≤0) and weak (−1, to −1 at 1) adjustments, `PartyLevel` (most common, higher on a tie), `Degree` (±10, natural 20/1 shift a step), `Treasure` (a level's budget, or an encounter's share; `blurb` drops an item's leading Activate/Requirements lines).
- `text.go`: the terminal sheet (`orgs rpg show`, `orgs rpg random -game pf2e`).

## Server (`internal/app/orgs/ttrpgpf.go`)

Builder sessions through `/dnd/session`, `/dnd/answer`, `/dnd/save`, `/dnd/levelup` when the game is pf2e; `/ttrpg/sheet`, `/ttrpg/sheet/state` (`{file, set, rest, dc}`); `GET /ttrpg/pf2e/{kind}` (conditions, spells by tradition and rank, creatures with `q`/`min`/`max`/`trait`/`id`/`adjust`); `POST /ttrpg/pf2e/encounter`, `POST /ttrpg/pf2e/treasure`. `pfSummary` gives the party lists and the tracker a member's Perception as `Init`. **SDOC blocks sit right above declarations: never `gofmt` this file.**

Generators: with `pf2e`, NPCs are `PathfinderAncestries` (name families in `familyFor`), the race field reads "Ancestry"; prices stay in cp/sp/gp (`TestPathfinderForge`).

## worg

- `PathfinderSheet.tsx`: the sheet on the shared paper (`paperVars` from `dhLook.tsx`, a crimson accent), played inside `SheetTable.tsx` (dice thrown and kept in the session, the session drawer with `PfDrawer` on top, skins: "Game sheets at the table" in `docs/claude/worg.md`), with health (dying/wounded/doomed), valued conditions, checks and strikes that roll (MAP chips; a critical doubles the damage), spell damage chips and dice in feats and spells that roll, casting (slots, focus, preparing), gear and coin, rest and level-up dialogs (`LevelUpDialog` from the Daggerheart sheet with this game's colours). `Files.tsx` picks it for a pf2e file; the builder previews it (`PfSheetView`).
- `pfcombat.ts` (pure, tested): creatures from the server, encounter maths, the tracker's conditions and turns (`pfNextTurn`: frightened falls by one at the end of the creature's own turn; actions and reaction come back at the start of it; `actionsFor` = 3 − slowed − stunned + quickened).
- `PfCreatureBlock.tsx` (a Monster Core stat block), `PfEncounterBuilder.tsx` (the D&D builder's layout over XP; per-group weak/base/elite; Suggest fills the chosen threat from the list; draft in `localStorage` `worg.pfencounter`), `InitiativeTracker.tsx` (when `system.id === 'pf2e'`: creature search, action pips, valued conditions, the creature's block in Details), the Forge's `PfTreasurePane`.
- On the DM screen (`DungeonScreen.tsx`, `pfGame`): a room's monster names are looked up among Monster Core's creatures (`elite ogre warrior` works); a fight from the builder arrives with the creatures' initiative rolled (`joinFight(…, rollNow)`) and the players' left for them.

## Twins (also in the root list)

`Rate`, `CreatureXP`, `Budget`, `EliteLevel`/`WeakLevel`, `PartyLevel`, `Degree` (`gm.go`) ↔ `rate`, `creatureXP`, `budget`, `eliteLevel`/`weakLevel`, `partyLevel`, `degree` in `worg/src/pfcombat.ts` (same cases in `TestRate` and `pfcombat.test.ts`). The builder rates in the browser for speed; `/ttrpg/pf2e/encounter` answers the same for anything else that asks.

## Testing

`go test ./internal/common/pf2e/` (every class to 20, round trips, rests, treasure), `./internal/app/orgs/ -run 'Pf|Pathfinder'` (`TestPathfinderThroughTheBuilder` walks a whole character from the builder through play, level up, creatures, an encounter and treasure), `./internal/common/dnd/randgen/ -run Pathfinder`; worg `CI=true npx react-scripts test --watchAll=false pfcombat`. Look at the sheet, tracker, encounter builder and forge in light and dark against a throwaway server.
