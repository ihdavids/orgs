# Notes on Blades in the Dark (`internal/common/bitd`)

Loaded when working in this directory. Game id `bitd` (`ttrpg.Blades`, `Turns: "clocks"`).

The shape is the other games', with two differences:

- The server file `internal/app/orgs/ttrpgbitd.go` registers through `registerGame` (`ttrpggames.go`), not through cases in the shared handlers.
- A **crew** is a second kind of sheet.

User guide: `docs/bitd.org`.

## Licence: what may ship

- **SRD** (CC-BY 3.0, One Seven Design). The attribution is in `Notice`, at the top of every SRD-derived data file, and in the guide.
  - Text taken verbatim from `bladesinthedark.com`: the special abilities, crew abilities, claims and upgrades.
  - The vices, traumas, gangs, edges, flaws and entanglements come from the SRD's pages too.
  - A one-off scratch script read the SRD pages into the yaml; there is no generator in the repo, so edit the yaml by hand.
- **Not in the SRD, and not here.** These are left out:
  - the book's playbooks (Cutter, Hound…) and its crew types (Assassins, Bravos…);
  - its city (Doskvol/Duskwall, the Shattered Isles);
  - its factions and NPCs.
- **Our own work**, written in their place:
  - the archetypes (`core-archetypes.yaml`, seven SRD abilities each);
  - the crew kinds;
  - heritages, backgrounds, factions, districts and names.
- `TestDataReads` fails if our own files name the book's setting or playbooks.

## Rules worth knowing

- **Pool** (`dice.go`, twin of `worg/src/bitd.ts`, with the same cases in `TestRead` and `bitd.test.ts`):
  - the highest die counts;
  - 2+ sixes is a crit;
  - a rating of 0 rolls 2 and keeps the **lowest**, with no crit. Two sixes on zero dice is a plain success.
- **Resistance** costs `6 - highest` stress; a crit is `-1` (clears 1).
- **Ticks**:
  - for projects, healing and heat: 1 / 2 / 3 / 5 by result;
  - by effect: zero 0, limited 1, standard 2, great 3, extreme 4. Extreme is our reading; the SRD gives no number.
- **Harm**:
  - Each level holds 2 / 2 / 1 / 1 injuries, and a full row pushes the harm up (`AddHarm`).
  - Writing harm clears the healing clock.
  - A full clock (4, or 3 with Vigorous) lowers every harm a level.
- **Stress** has 9 boxes:
  - At 9 the sheet says "take a trauma". The `trauma` kind then clears stress.
  - 4 traumas retire the scoundrel.
  - Crew upgrades Composed and Hardened add boxes: `CrewSheet.StressBonus`/`TraumaBonus`. The character sheet does not apply them; it only receives them in the sheet answer's `crew`.
- **Attribute rating** is how many of its four actions have a dot. Xp tracks: attributes 6, playbook 8, crew 8 (the sheet's counts; the SRD pages don't give them).
- **Creation**:
  - The playbook's 3 dots arrive as the points prompt's field `bonus`; 4 more are spent there.
  - No action above 2 at creation.
  - Advances cap at 3, or 4 with the crew's Mastery (read through `BITD_CREW_FILE`).
- **Crew**:
  - Tier 0, strong hold, 2 coin.
  - Rep 12 less turf, never under 6.
  - 9 heat makes a wanted level (max 4).
  - The vault holds 4, then 8 or 16.
  - Developing: a weak hold turns strong. A strong hold pays (Tier+1)×8 coin for the next Tier and turns weak.
  - A crew advance gives each member Tier+2 stash, which the server writes.

## Files

- `BITD_PLAYBOOK` marks a character; `BITD_CREW` marks a crew (its kind).
- Both go through `ttrpg.Drawer`/`SetProps`, so play edits only those lines.
- `Refresh`/`RefreshCrew` rewrite the drawer and the generated sections (`Actions`, `Special abilities`, `Crew abilities`, `Upgrades`) and keep everything else.
- The sheet reader answers crews too, with `stats.crew = 1` and `class "Crew: …"`, so `/dnd/characters` lists them for Files.

## Server

- `bitdStart` takes `NewSessionRequest.Setting` `crew`/`character` to skip the start question (the CLI's `-setting crew`).
- Saves go to `characters/` or `crews/`.
- `/ttrpg/bitd/{kind}` answers `classes` as the playbooks, so `orgs rpg list -game bitd` works with the CLI's default kind.
