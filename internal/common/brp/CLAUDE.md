# Basic Roleplaying (`internal/common/brp`, ttrpg id `brp`)

Chaosium's percentile system, end to end: data, builder, sheet, rests and experience, creatures, fight weighing. Server half `internal/app/orgs/ttrpgbrp.go` (hooks, sheet reader, `/ttrpg/brp/{kind}`, `/ttrpg/brp/encounter`, `/ttrpg/brp/creature`; test `ttrpgbrp_test.go`); worg `src/brp.ts`, `components/BrpSheet.tsx`, `BrpTracker.tsx`, `BrpForge.tsx`; guide `docs/brp.org`.

- **Copyright.** BRP's rules are under the ORC License, but no free SRD text could be fetched, so everything shipped is facts (numbers, procedures) in our own words, and the skills, professions, weapons, armor and creatures in `data/*.yaml` are our own lists. Never use Chaosium's trademarks (game titles) except in the attribution (`Notice`, from `ttrpg.Of(ttrpg.BRP)`). The fight weighing (`gm.go` `Worth`/`Rate`) and the creature generator are ours: BRP has no encounter budget.
- **Success levels** (`Thresholds`): critical = ceil(chance/20), at least 1; special = ceil(chance/5); fumble = 00 plus the top twentieth of the chance of failing (rounded up), never at or below a success. A roll of 100 is 00.
- **The file**: one drawer, prefix `BRP_`, marker `:BRP_CHARS:`. `SKILLS` holds only skills that are not at their base; base formulas (`dex*2`) are worked out from the characteristics. Specialties are slugged with their bracket: `knowledge(history)`. A trained specialty hides its unnamed root on the sheet. `Org` → `Parse` → `Org` is identical (`TestRandomBuildRoundTrips`, 25 seeds); `Refresh` keeps the player's own sections.
- **The builder** is Cosmere's walker copied (every answer replayed from the start with the seed). The characteristics step is a points prompt whose rolled values come from their own seeded rng (`seed*31+5`), so a replay rolls the same numbers. Specialty answers come in sorted order of the skills that need one.
- **Experience**: tick (`CHECKS`) skills that succeeded in play; the `session` rest (or level-up) rolls d100 for each, over the skill or 96+ improves it by 1d6 or a flat 3 (`how`). `Sessions` stands in for a level (`FromLevel`).
- **Hurt** (`rest: hurt`, args damage/armor/wound): armor comes off first; damage taken of at least `MajorWound(hp)` = half the hit points (rounded up) adds a major wound; 0 or below is "dying".
- **Settings**: extra yaml (`skills.yaml`, `skills-mine.yaml`, …) is read from `~/.orgs/brp` only; there is no `server.brp` path yet.

Twins (for the root list):
- success levels, resistance, damage modifier, hit points, major wound, the fight weighing: `rules.go`/`gm.go` ↔ `worg/src/brp.ts` (same cases in `brp_test.go` and `brp.test.ts`).

Not done: a powers system (POWERS is free text with its PP); a `server.brp` handbook path; html/pdf export of the sheet (`orgs rpg sheet` needs the dndsheet exporter to learn the game); hit locations.
