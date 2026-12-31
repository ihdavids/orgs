# Notes on the Cosmere RPG (`internal/common/cosmere`)

Loaded when working in this directory. The shape is Daggerheart's and Pathfinder's (`internal/common/daggerheart/CLAUDE.md`): a pure engine here, a server file (`internal/app/orgs/ttrpgcos.go`), dispatch in the shared `/dnd/session|answer|save|levelup` and `/ttrpg/sheet[/state]` handlers, worg pages. User guide: `docs/cosmere.org`.

## One game, two worlds

- `ttrpg.Cosmere` is the game; `stormlight` and `mistborn` are its **settings** (`System.Settings`, `ttrpg.SettingOf`, `SettingFor`). Every rule, ancestry, path, talent, item and adversary carries a `Setting` (empty = both). `Normalize("mistborn")` is `cosmere`, so the setting word in `#+RULESET:` reads as the game everywhere and as the world here.
- Which world a file is in: `cosSettingFor` - its own `#+SETTING:`/`#+RULESET:`, else its campaign's. A campaign made for `mistborn` writes `#+RULESET: mistborn` (`rulesetWord` in `dndcampaign.go`; it used to write `cosmere` and lose the world) and answers `setting` on the campaign and every `campaignRef` (worg's `CampaignRef.setting`: the forge's and tracker's default world).
- CLI: `orgs rpg … -game cosmere -setting mistborn`, or `-game mistborn` (`normGame` in `cmd/oc/commands/rpg/games.go`).

## Data and copyright

There is no open licence. The repo ships facts (numbers, names of rules) and our own wording only, never the books' text. `data/*.yaml` were assembled from the free starter rules, GM overviews and pregens by a scratch script; the improvised/unarmed weapon rows were dropped (unarmed is `UnarmedDie(str)`: 1 / 1d4 / 1d8 / 2d6 / 2d10 by Strength band, a "1" being 1 + Athletics with no roll). Handbook data goes in yaml under `server.cosmerePaths` (default `~/.orgs/cosmere`), merged by `setting/name`. Known gaps: talent trees past the pregens' talents (the builder lets a talent be skipped or written in, and `Unspent` says "N talents to choose from your handbook"), surges, most adversaries (two full Mistborn stat blocks; the rest `Partial`), starting skills of the heroic paths (from memory: agent→insight, envoy→discipline, hunter→perception, leader→leadership, scholar→lore, warrior→athletics). A printed pregen can disagree with its own numbers (Korril's Unarmed is printed +2 with Athletics +1); the sheet follows the rule.

## Rules worth knowing

- Defenses 10 + a pair of attributes (str+spd, int+wil, awa+pre); health 10 + Str then the advancement table; focus 2 + Wil; Investiture 2 + max(Awa, Pre), only for the Invested; expertises 2 cultural + Int (a pregen may carry more - the sheet then shows the count only).
- Plot die: 1 → Complication +2, 2 → Complication +4, 5–6 → Opportunity (`PlotFace`).
- Rests (`rest.go`, `RestKinds`): `recover` (once a scene, `Recovered`), `short` roll the recovery die split health/focus (`split`, plus an ally's Medicine as `bonus`), `long` fills everything and lowers Exhausted by 1, `scene` clears `Recovered`, `vial` (Mistborn) / `breathe` (Stormlight) refill Investiture. Deterministic per seed.
- The builder is the dnd `Prompt` protocol with one new kind, **`points`** (attributes, skills): answers are `Numbers`, but level-up answers only travel as `map[string][]string`, so they are encoded `id=n` (`numbersOf`). A skip-only prompt with nothing to roll is auto-skipped by the walker; the story prompt is `AllowRandom` with `goalIdeas`/`connectionIdeas` so a rolled character has one. A "start" step picks a new character or a pregen (`FromPregen`).

## GM side (our own weighing, labelled so)

- `gm.go`: `Threat` = `RoleWorth` (minion ½, rival 1, boss 4) scaled by tier difference; `Rate` against the party (`PartyTier`), `DifficultyOf` easy/fair/hard/deadly. Twin of `worg/src/cosmere.ts` (root list of twins). `MakeAdversary` builds a stat block for a kind (soldier, brute, skirmisher, marksman, schemer, invested), role and tier; `RandomName` uses invented names, never the novels' characters.
- `POST /ttrpg/cosmere/adversary` `save` is a file under the first org directory when relative (it once wrote beside the server: `insideOrgDirs`'s resolved path was ignored). `TestCosmereThroughTheBuilder` saves with a relative name to pin it.

## worg

- `CosmereSheet.tsx` (`CosmereSheetView` for the builder's preview): the printed sheet's layout, accent per setting, steppers writing `COS_DAMAGE`/`COS_FOCUS_SPENT`/`COS_INVESTITURE_SPENT`, conditions `, `-joined and injuries/gear `; `-joined (as `orgfile.go` reads them), a "Raise the stakes" toggle that adds the plot die to the next roll (`cosmereTest`), rests through `/ttrpg/sheet/state` (`rest`, `split`, `bonus`), level-up through the Daggerheart sheet's `LevelUpDialog` (which now understands `points`). Hooked into `Files.tsx` (`SHEET_GAMES`) and `CharacterBuilder.tsx`.
- `PhaseTracker.tsx`: the DM screen's tracker when the map's game has `turns: phases`. Fast PCs → fast adversaries → slow PCs → slow adversaries; a boss acts in both adversary phases; players switch fast/slow per round; people are ticked off per phase (`markActed`), not walked by a pointer, since a phase's members go in any order. Numbers in `Combatant.cos` (`CosStats`). Damage typed is reduced by Deflect. PC changes go to their sheet. Adversaries are added here (the encounter button opens the tracker for this game), weighed with `rate`.
- `CosmereForge.tsx`: the forge's Foes tab (Cosmere maps only; a remembered `foes` tab falls back to People elsewhere).
