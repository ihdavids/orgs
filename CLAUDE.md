# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project overview

`orgs` is a Go-based Org Mode server + CLI. A single binary (`cmd/orgs`) is both:

- the HTTP/HTTPS server: watches org files, parses them, serves a REST API, runs background plugins;
- the command-line client: the first positional argument picks a subcommand from the registry (`serve`, `agenda`, `refile`, `grep`, `capture`, `export`, …), which talks to a running server over REST.

`cmd/docex` scrapes `SDOC:` / `EDOC` marker comments out of the Go sources into documentation; not needed for normal builds.

Go module: `github.com/ihdavids/orgs` (Go 1.24, toolchain 1.24.2). Tests sit beside the code in most packages (the server package alone has hundreds); the TypeScript halves of the twins below are tested in `../worg` and `../vscode-org-everywhere`.

## Build and run

The worg frontend is embedded from `worg/` (`worg/embed.go`) and served by `StartServer`. `tools/buildworg.sh` builds worg from `../worg` and pulls the result in, clearing old files first because build names carry content hashes and a plain copy leaves every previous build in the binary. The built app asks the page's own origin for the api, so any port works. The script then stores every compressible file as `name.gz` with no plain copy (41 MB of embed became 16 MB); `worgHandler` (`internal/app/orgs/worgserve.go`) hands the `.gz` as it is to a browser that takes gzip and unzips it for one that does not, caches `static/` (hashed names) for a year as `immutable`, and gives everything else an ETag with `no-cache`. A plain `http.FileServer` over the embed sent the whole 6.7 MB bundle on every reload: embedded files have no modification time, so there was nothing to revalidate against. A file added to `public/` whose name `embed.go` lists exactly needs a trailing `*` there if it is over 1 KB and compressible.

`templates/`, `web/` and `webfonts/` are embedded too (an `embed.go` in each). `internal/assets` unpacks them once to `<user cache>/orgs/builtin-<content hash>/` and puts that folder **last** on every search path: configured `templatePath` (or `templateImagesPath`/`templateFontPath`, `./web`), then `./templates`, then the built-in copy. Unpacked rather than read through an `fs.FS` because pongo2 `{% include %}`, latex, the dnd library and the file servers all want real paths. Look a template up with `assets.FindTemplate`/`GlobTemplates` (or `PlugExpandTemplatePath`/`Tempo.ExpandTemplatePath`, which use them), never by joining `./templates` yourself, or a server started outside the repo can't find it. The built-in dnd folder is added only when no template folder has a `dnd/` of its own, because a module loaded twice appends its lists twice. `/web/` and `/webfonts/` serve the old web pages and font awesome.

Version: `common.Version`/`Commit`/`BuildDate` (`internal/common/version.go`) are set with `-ldflags -X`; a plain `go build` says `dev` plus the vcs commit. `orgs version` (works with no config) prints it and the server's; `GET /version` (`internal/app/orgs/version.go`) adds the latest github release and `updateAvailable`, cached 6h, off with `server.noUpdateCheck`. Releases: push a `v*` tag; `.github/workflows/release.yml` runs `.goreleaser.yaml` (linux/darwin/windows × amd64/arm64, `CGO_ENABLED=0`, `-s -w`).

- Subcommand flags go *after* the subcommand (`./orgs serve -port 8010`); a flag before it is consumed by the global parse and the command list is printed instead.
- **`GET /server/status`** (`internal/app/orgs/serverstatus.go`, wire type `common.ServerStatus`) is what a running server is doing: files loaded and the ones it could not read (`noteLoadError` in `LoadFile`), watcher failures under `canWatchFail` (note the yaml key's spelling), the reload counter, every open `/events` stream with its address (`Streams()` in events.go) and dropped events, plugins (`common.PluginStates`: `StartPlugin`/`UpdatePlugin` recover a panic and note it - an `Update` panic used to kill the server), the https certificate's expiry, what the embedded worg was built from (`worg/build.json`, written by `tools/buildworg.sh`), auth lifetimes and memory. Also published to expvar, so `GET /debug/vars` has it as `orgs`. `orgs doctor` reads it and compares the worg stamp with `$WORG` or `../worg`. (`GET /status` is the default TODO keywords, not this.)
- `ORGS_PPROF=localhost:6060 ./orgs serve` serves Go's profiler on its own listener (`internal/app/orgs/pprof.go`): `go tool pprof -sample_index=alloc_space http://localhost:6060/debug/pprof/heap`. On macOS judge memory by `vmmap --summary <pid>`'s "Physical footprint", not RSS, which counts the mapped binary.
- **`cmd/orgbench`** measures a server on generated notes (deterministic per `-seed`): `go build -o /tmp/orgs ./cmd/orgs && go run ./cmd/orgbench -orgs /tmp/orgs -files 3000 -out before.json`, then the same with `-compare before.json`. It times loading, each common read warm and **straight after an edit to another file** (the column that shows an index rebuilt for the whole database on every save), the edits themselves, and memory; `-profile dir` saves heap profiles (after load, at the end) and CPU profiles of the requests. Build the binary to compare outside the repo (or with `GOWORK` pointing at a scratch `go.work` to try a local go-org).
- **`tools/screenshots/idle.mjs`** measures what worg costs while nobody touches it, view by view (agenda, spreadsheet, character sheet in worg and as exported html, DM screen, gantt, search, files): headless Chrome against the screenshot demo server, a settle, then a quiet window of main-thread time, CPU of Chrome's processes and of the server, timers and frames that fired by where they were set, running CSS/SMIL animations, requests and a CPU profile. `node idle.mjs [-secs 45] [view...]`, `-compare old.json` for the change per column, `-reduce-motion`, `-still` (CSS animations paused, to see what they cost), `-pause <regex>` (only those). Headless renders without the GPU, so compare runs with each other. First run (2026-12-31): every view sat within about 0.5% main thread of a blank tab except the DM screen (~8%, ~14 layouts/s), all of it the map's endless CSS animations on SVG; they are canvases now and stop when idle (`ambient.ts`, notes in `docs/claude/worg.md`). Its `-settle 200` waits past that idle stop. Its counts of timers and frames come from wrapping them, which costs a little script time of its own.
- The HTTP listener runs in a goroutine while HTTPS blocks: with `allowHttps: false` the process falls through both and exits, so a throwaway server on another port still needs `allowHttps: true` and a cert to stay up.

```sh
# Build everything (binaries land in the current directory or GOBIN):
go build ./...

# Build just the main binary explicitly:
go build -o orgs ./cmd/orgs

# Start the server (reads ./orgs.yaml by default, falls back to ./orgc.yaml):
./orgs serve                       # uses config
./orgs -config /path/to.yaml serve # override config file
./orgs serve -port 8010 -tlsport 443

# Run a client command against a running server:
./orgs -url http://localhost:8010 <command> [flags...]

# Build the doc extractor:
go build -o docex ./cmd/docex
```

`orgs export`:
- Writes **here** (client side) by default; `-local` makes the server write at that path on its own disk. (It used to be reversed, so `orgs -url https://box:8010 export -out ./notes.html` wrote on box.)
- `-f pdf` is not an exporter call: the pdf exporter writes a file and returns nothing to a string, so `/pdf` is its own endpoint answering with bytes, cached against the org file's state when built.
- `-rel` writes image/attachment links relative to the `-out` file's directory (`relto=` on `/file/{type}`, handled in `plugs.MediaURL`) instead of `/images/<path under the first org dir>`, for a page published beside its pictures. Without `-local` the client sends its own absolute directory, so it only lines up when the server shares this disk.
- `-list` / `-list-themes` ask the server. `/exporters` exists for `-list` because an exporter compiled in but not named in the yaml is absent as far as a request is concerned, and its refusal looks identical to one for a nonexistent exporter.

No Makefile, no lint config. Checks: `go vet ./...`, `go build ./...` and `go test ./...`, all three clean; `.github/workflows/ci.yml` runs them on every push, in UTC on Linux, so a test must not depend on the local zone or the wall clock (pass a fixed `now`, as the tracker tests do). Server tests are quiet; `ORGS_TEST_LOG=1` shows the server log (`internal/app/orgs/main_test.go`).

## Configuration

`Config.ParseConfig` in `internal/app/orgs/settings.go` is the authoritative loader.

- `flag.Parse()` runs **twice**: before the YAML load (so `-config` can name a file) and after (so flags override YAML). Register flags in `SetupCommandLine` / `AddCommands` before the first parse.
- `Conf()` is a lazy singleton; most code uses `orgs.Conf()` rather than passing config around.
- One `Config` struct holds server settings (`Server *common.ServerSettings`) and CLI-only options (`Url`, `Token`, `EditorTemplate`, `Aliases`). The CLI reads `orgs.Conf().Url` for the server. `Token` stores the JWT from the last `login` and is applied as a Bearer header on startup.
- Aliases (`aliases:` in YAML) are expanded in `cmd/orgs/main.go` *before* dispatch, so `args[0]` may become a multi-word command + flags.

## Architecture

Bug histories (what broke, how it was found, how it was fixed) are in `docs/claude/bug-history.md`. Read it before changing a section's code if the section points there.

### Traps that apply everywhere

Each of these comes up in several features below. They are stated once here, and sections refer to them by name (e.g. "see **Traps: line edits**").

- **Pointer trap.** go-org produces pointers for nested nodes: `*org.Headline`, `*org.Block`, `*org.Drawer`. A `case org.Headline` (value) type switch never fires and fails silently. The exception is `Block.Result`, which is a `Result` value, not a pointer.
- **Column-zero drawers (fixed in go-org, 2026-10-02).** A drawer, block or planning line written in column zero (what Emacs writes since org 9.5) used to end the headline's body and hoist the rest of the heading, children included, to the top level of `Document.Nodes`, leaving `Headline.Properties` nil. The cause was `parseHeadline`'s stop treating those tokens as headline boundaries (`~/dev/go-org/org/headline.go`, pinned by `headline_body_test.go`). The workarounds written for it are gone (2026-11-17): read properties with `sectionProps`/`propsOfSection` or `Headline.Properties`, and walk `Headline.Children`. Code that edits a heading still reads the same properties off the lines it is about to edit (`propsFromLines`, `headingPropsIn`), so the read and the edit agree; that is not a workaround. Writing a column-zero drawer in a file that already has them is matching Emacs's style, also not a workaround. The only top-level nodes are now those above the first heading (the file's own drawer and preamble).
- **Date ranges (fixed in go-org, 2026-10-03).** `<a>--<b>` used to parse as two timestamps, the heading keeping the *second* as its date, with no end. It is now one timestamp with `End` set (`parseTimestamp` in `~/dev/go-org/org/inline.go`, pinned by `timestamp_range_test.go`), and `OrgDate.ToString`/`ToDate` write ranges the way org spells them (`<a>--<b>`, or `<a 10:00-12:00>` within a day) instead of `<a -- b>`. A run of days whose stamps are each a span of the day (`<2004-08-23 Mon 10:00-11:00>--<2004-08-26 Thu 10:00-11:00>`) has `Start`/`End` as the whole run and keeps the inner two times in `FirstEnd`/`LastStart`, so it writes back as written; the html writer prints a range as two stamps.
- **Line edits, not document rewrites.** Writing a parsed document back (`WriteOutOrgFile`) re-indents every drawer, reflows every table and loses timestamp spellings across the whole file. Every write splices only the lines it changes.
- **Re-measure after the line count changes.** After any edit that adds or removes lines, the heading's extent has to be found again. Measuring once and reusing it writes the next edit into the wrong heading, and the write still reports success. A request that makes several edits to one heading holds a `headingLines` (`internal/app/orgs/lineedit.go`): `readHeadingLines`, then every edit through `h.Set(...)`, which measures again each time, then `h.Write()`. `From` is not looked for again, so an edit must not add or remove lines above the headline.
- **Hashes.** A heading hash is base64 already. In a url path it must be encoded again (`commands.HashPath`): `GetHash` base64-URL-decodes the segment, and a raw `+` or `/` mangles it into "no heading with that hash". A hash is accumulated from the file name and the titles before it, so **any edit to a file can change the hashes of every heading after it**. (An untitled heading used to share the previous heading's hash and be its own parent - see bug-history, 2026-10-10.) Sections register into `ByHash`/`ById`/`ByCustomId` lazily as queries walk them, not at load, so an index must be built on a miss: look a hash up with `FindByHash`, never the raw `ByHash` map, which also misses straight after any write to the file (a handler answering `Ok` having done nothing was the result). A re-read of a file remembers which old hashes became which new ones (`hashforward.go`), so `FindByHash` still finds a heading for a client holding a hash from before an edit - but only when the match is unambiguous (one `:ID:`, a title unique among its siblings on both sides, or a rename at the same row); otherwise it misses as before. So the hash a request came with may not be the section's `Hash`: get the file with `FileFromSection(sec)`, never `ByHashToFile[hash]`.
- **Caches key on `OrgDb.ReloadIndex`.** The link, record, code and hash indexes are rebuilt when it changes. Anything that writes a file bumps it, so nothing behind those caches goes stale. Per-file caches (`FileParts` in `fileparts.go`, the agenda's `agendaparts.go`) key on each file's version instead, so one save rebuilds one file: a part may read only its own file (the agenda falls back to one walk for a query naming a function that reads others), and settings a part depends on must clear it on `ReloadConfig`. `NewParallelFileParts` builds on every core and is only for a build that writes nothing shared.
- **Stdout is the answer.** Logs, plugin chatter and every diagnostic go to stderr, because `-json | jq`, `-local` and `orgs mcp` all share stdout with the result.
- **Org dates cross the wire as wall-clock fields, not instants.** The server writes a timestamp with an offset worked out from the OS's tzdata; the browser converts it back with its own ICU copy, and the two disagree whenever the rules changed (tzdata 2026b has America/Vancouver on UTC-7 for good from 2026-11-01; browsers and Electron with 2025b fall back to -8). `new Date(x.Start)` then reads Monday midnight as 11pm Sunday. Read server dates with `orgMoment` (`worg/src/orgtime.ts`), which ignores the offset. Real instants (a focus record's end, a clock stamp's ISO time) stay `new Date`.
- **A browser holds six connections to a server, across all its tabs.** Every `EventSource` is one held for good, so a worg page holds exactly one: `openEventStream` (`worg/src/eventStream.ts`) asks for the union of the kinds its listeners want and filters per listener; the focus timer uses it too. Four streams (a DM screen's focus, watches and reloads, and a players' screen beside it) left requests queued forever - a POST, the effects script - with no error anywhere.
- **A field worg saves on a map needs its Go twin.** `.dungeon.json` and a world's overlays go through `randgen.Dungeon`/`randgen.World` on save, so a TypeScript-only field (`auto`, `settle`, a hex grid's `colour`, `lights`) is silently dropped by the next save. Add the Go field in the same change.
- **Media paths are resolved server side.** A link in an org file is relative to that file (then to its own org directory, then the others: `common.ResolveFromFile`), while `/images/` serves every org directory - `/images/x` for the first, `/images/~N/x` for the Nth after it (`common.MediaPath`/`MediaFile`, `orgMediaHandler` in `orgdirs.go`); the client knows none of this. Resolve through `MediaSrc`/`plugs.MediaURL`/`mediaURL` and hand out a path (`/images/...`), never a `http://localhost:port` url, so the page works from any host (including a phone). Never strip `/images/` and join the rest onto `OrgDirs[0]`: read it back with `common.MediaFile`.
- **Several org directories.** `server.orgDirs` is a list, and a file belongs to its own (`common.OrgDirIndex`/`HomeOrgDir`, `homeOrgDir` in the server): its relative links, pasted pictures (`imageDir(file)`), new attachment folders (`common.AttachRootFor`; an id folder already under the first directory's root is still found there) and a split's relative `To` hang off that directory. `OrgDirs[0]` is right only for things with no file in hand: a configured relative folder (sounds, voice, dnd shared, the trigram index), a new file named with no directory. `GET /orgdirs` names them (`common.OrgDirNames`: last folder, parents added until unique) and `common.OrgDirLabel` shows a file as `name/path-under-it`; worg's files tree puts each directory at the top, `orgs files -dirs`/`-dir` list and filter them, `FindByFile`/`ResolveOrgFiles` take that label.
- **Logic said twice must change together.** Each of these exists in two or three languages because a round trip or a server would defeat its purpose. Nothing at build time notices when they drift:
  - `common.ClientHash` ↔ `worg/src/clienthash.ts` (pinned by the same vector in `TestClientHashVector` and `clienthash.test.ts`)
  - `internal/common/dnd/fuzzy.go` ↔ `worg/src/fuzzy.ts` ↔ the dnd sheet's palette JS ↔ `templates/html_docs_app.js`
  - `HealthLevel` ↔ the sheet's `hpLevel` (`TestHealthBands`)
  - record field kinds: `fieldOf` ↔ `records.ts`; occasions: `birthdayFields` ↔ `CELEBRATIONS`
  - habit tone rules: `cmd/oc/commands/habits/view.go` ↔ `worg/src/habits.ts`
  - capture template grammar: `internal/common/captemplate.go` ↔ `worg/src/capture.ts`
  - code block header order: `headerLine` in Go ↔ `headerLine` in `worg/src/code.ts`
  - note line breaks: `orgBreakLines`/`orgStripBreaks` ↔ the sheet's `orgToHtml`
  - query functions: the map in `internal/app/orgs/todo.go` ↔ `QUERY_FUNCTIONS` in `worg/src/orgquery.ts` (a function missing there still works, it just is never suggested)
  - flashcard sessions: `worg/src/drill.ts` ↔ `cmd/oc/commands/drill/session.go` (same scenarios in `drill.test.ts` and `session_test.go`)
  - gantt scheduling (EFFORT, AFTER/ORDERED chains, weekends, critical path, overdue/slipping): `resolveSchedule`/`ganttFromTasks`/`healthOf` in `worg/src/gantt.ts` ↔ `cmd/oc/commands/gantt/schedule.go` (same scenarios in `gantt.test.ts` and `schedule_test.go`); colour schemes and palettes: `ganttcolor.ts`/`ganttstyle.ts` ↔ `gantt/color.go`
  - kanban boards (which column a card lands in, colours and the `autoSwatch` hash - UTF-16 units, 32-bit wrap -, manual order arithmetic, default status columns): `worg/src/kanban.ts` ↔ `cmd/oc/commands/kanban/model.go` (same scenarios in `kanban.test.ts` and `model_test.go`); checklist counting: `checklistOf`/`bodyLines` in `worg/src/orgbody.ts` ↔ `kanban/draw.go` ↔ `checkItemRe` in `cmd/oc/commands/edit/edit.go` and `cmd/oc/commands/checklist/checklist.go` ↔ `checkItem` in `internal/app/orgs/checklist.go`
  - the letter a tick is written with (`server.checkboxMark`; a list keeps the letter it already ticks with): `common.TickMark`/`CheckboxMarkOf` (`internal/common/checkmark.go`) ↔ `tickMark` in `worg/src/checkmark.ts` ↔ `vscode-org-everywhere/src/checkbox-mark-model.ts` (same cases in `TestTickMark`, `checkmark.test.ts`, `test/checkbox-mark-model.test.ts`). go-org reads `[x]` as `Status` `X` and keeps the letter in `ListItem.Mark`
  - statistics cookies (`[n/m]`, `[%]`, parent boxes, `COOKIE_DATA`): `refreshCookiesAround` in `internal/app/orgs/statscookie.go` ↔ `refreshSection` in `worg/src/orgcmds.ts` (same cases in `statscookie_test.go` and `orgcmds.test.ts`)
  - where a citation key is being typed (`@` inside `[cite:…]`): `citeCtxRe` in `cmd/oc/commands/lsp/complete.go` ↔ `CITE_CONTEXT` in `worg/src/citecontext.ts` ↔ `citeContext` in `vscode-org-everywhere/src/completion-model.ts` (same cases in `TestCiteCompletion`, `citecontext.test.ts`, `completion.test.ts`)
  - column view (folding, sorting within parents, the `#+COLUMNS:` line edits, value filter, subtree totals, completions): `worg/src/columns.ts` ↔ `cmd/oc/commands/cols/model.go` (same scenarios in `columns.test.ts` and `model_test.go`); quick add: `parseQuickAdd` in `worg/src/ganttquick.ts` ↔ `ParseQuick` in `cols/model.go`
  - typed dates (`tomorrow`, `fri` - today counts -, `+2w`): `internal/orgdate` ↔ `parseWhen` in `worg/src/orgwhen.ts` (the file editor's date picker: the whole grammar, times, repeaters and `-3d` warnings; `orgwhen.test.ts` is `orgdate_test.go`'s table) and, for the day only, `parseWhen` in `worg/src/ganttquick.ts` (the gantt and column view quick add)
  - Daggerheart fights: `DamageSeverity`, `Cost` and `PartyTier` in `internal/common/daggerheart/gm.go` ↔ `severity`/`partyTier` in `worg/src/dhcombat.ts` and `TYPE_COST` in `worg/src/components/dhLook.tsx` (same cases in `TestRate`/`TestPartyTier` and `dhcombat.test.ts`)
  - Pathfinder encounters (creature XP by level difference, threat budgets by party size, elite/weak levels, party level, degree of success): `Rate`/`CreatureXP`/`Budget`/`EliteLevel`/`WeakLevel`/`PartyLevel`/`Degree` in `internal/common/pf2e/gm.go` ↔ `worg/src/pfcombat.ts` (same cases in `TestRate` and `pfcombat.test.ts`)
  - Cosmere fights (role worth, threat by tier, difficulty bands, party tier, the plot die's faces): `RoleWorth`/`Threat`/`Rate`/`DifficultyOf`/`PartyTier`/`PlotFace` in `internal/common/cosmere/gm.go` ↔ `worg/src/cosmere.ts` (same cases in `TestRate` and `cosmere.test.ts`); fast/slow phases are worg's alone (`PHASES`/`inPhase`)
  - Basic Roleplaying (success levels, resistance table, damage modifier, hit points, major wounds, our fight weighing): `internal/common/brp/rules.go`/`gm.go` ↔ `worg/src/brp.ts` (same cases in `brp_test.go` and `brp.test.ts`)
  - Fate (where a hit's shifts go - `PlanHit` -, and our conflict weighing `Worth`/`Rate`): `internal/common/fate` ↔ `planHit`/`worth`/`rate` in `worg/src/fate.ts` (same cases in `TestPlanHit`/`TestRate` and `fate.test.ts`)
  - Blades in the Dark dice (a pool's reading, zero dice, resistance cost, effect ticks): `internal/common/bitd/dice.go` ↔ `worg/src/bitd.ts` (same cases in `TestRead` and `bitd.test.ts`)
  - encounter difficulty (2014 XP thresholds, the crowd multiplier, truncating the adjusted XP) and finding a monster by a room's name for it: `thresholds`/`multiplier`/`rate`/`FindMonster` in `internal/common/dnd/randgen/encounter.go` ↔ `worg/src/encounter.ts` (same cases in `TestEncounterRatingVector` and `encounter.test.ts`; the 2024 budgets are worg's alone)
  - who a task is for: `assigneeOf` in `internal/app/orgs/insights.go` ↔ `assigneeOf`/`ASSIGNEE_PROPS` in `worg/src/ganttplan.ts`
  - the id a dependency names a heading by: `ganttIdFor` in `internal/app/orgs/ganttlink.go` ↔ `idFor` in `worg/src/ganttops.ts` (`TestGanttIdFor`)
  - day planner load, overlaps and first free slot: `planLoad`/`planOverlaps`/`planFreeSlot` in `internal/app/orgs/planner.go` ↔ `dayLoad`/`overlapPairs`/`freeSlot` in `worg/src/planner.ts` (same cases in `planner_test.go` and `planner.test.ts`)
  - the triage walk (which item is next, "3 of 12", keep place by file + outline path) and tally names: `Walker.Walk`/`tallyName` in `cmd/oc/commands/triage/triage.go` ↔ `nextUnseen`/`tallyName` in `worg/src/review.ts`
  - what a saved dungeon picture may contain: `safeSvg` in `internal/app/orgs/dnddungeon.go` ↔ `refused` in `worg/src/dungeon.test.ts`
  - dungeon room shapes: `inShape` in `internal/common/dnd/randgen/dungeongrid.go` ↔ `inShape` in `worg/src/dungeon.ts` (`TestRoomShapesTouchEverySide` and the matching case in `dungeon.test.ts`)
  - a generated map's fog square and its geometry: `randgen.FogCell`/`FitWorld` ↔ `fogCell`/`worldDungeon` in `worg/src/dungeon.ts`; the hex layout `mapgen.HexCenter` ↔ `hexGridPath` in `worg/src/dungeonrender.ts` (the overlay must lie on a hex world's hexes)
  - which bytes are a picture a dungeon may be saved with: `pictureExt` in `internal/app/orgs/dnddungeon.go` ↔ `sniff` in `worg/src/uvtt.ts` (`TestPictureExt`, `uvtt.test.ts`)
  - focus countdown and status wording (`🍅 12:31 Write the report`, `☕ 4:59 break`): `cmd/oc/commands/focus/format.go` ↔ `worg/src/focus.ts`
  - a play session's timeline (fights, beats, how annotations hang on blocks, midnight): `tlEvents` and its helpers in `templates/dnd_character_html.tpl` ↔ `worg/src/timeline.ts` (the session in `dndtimeline_test.go` is the one in `timeline.test.ts`)
  - D&D prep's note leads: `ThreadNote`/`NpcNote` (`*Loose thread.*`, `*NPC: Name.*`) in `internal/common/dnd/prep.go` ↔ `readNote` in `worg/src/recap.ts`; the sigils (`?`, `@Name:`) `ParseQuickNote` ↔ the quill's `typed` in `worg/src/components/QuickQuill.tsx` (which switches kind as you type and sends `kind` itself)
  - the 3D dice (solids, numbering, physics, marble, melt, knock): the sheet's `DiceBoard` ↔ `worg/src/dice3d.ts` (worg's also turns the top numeral upright and has no spell flourishes). The sheet's casting effects are **not** copied: `tools/dicefx/extract.py` lifts the dice board, elements, spell flourishes and sounds out of the template by their section comments into `worg/public/dicefx.js` (`window.OrgsFx`) on every `buildworg.sh`, and fails if a section is renamed. Fix an effect in the sheet
  - prose for the checkers (which lines and spans are prose, not markup): `proseSpans` in `worg/src/writing.ts` and `paragraphsOf` in `worg/src/prose.ts` ↔ `cmd/oc/commands/lint/prose.go` (a simplified regex copy)
  - writing goals arithmetic (streak, longest, pace, sums): `worg/src/rhythm.ts` ↔ `cmd/oc/commands/writing/rhythm.go` (same scenarios in `rhythm.test.ts` and `rhythm_test.go`)
  - a writing snapshot's heading path and word count: `headingsOf`/`headingTitle` in `worg/src/writing.ts` and `take` in `WritingParts.tsx` ↔ `cmd/oc/commands/writing/outline.go`
  - a local model name each runtime takes: `llamaRefRe`/`hfRepoRe`/`lmsKeyRe` (`locallamacpp.go`, `localhf.go`, `locallmstudio.go`) ↔ `validName` in `worg/src/localllm.ts` (the server checks again, so drift only shows as a refusal with a different wording)
  - an org link written from a url and title: `common.OrgLinkText` ↔ `orgLink` in `worg/src/orgprotocol.ts` (same cases in `TestOrgLinkText` and `orgprotocol.test.ts`)
  - which org directory a file is in and its label (`OrgDirIndex`, `OrgDirLabel`; deeper directory wins): `internal/common/orgdirs.go` ↔ `worg/src/orgdirs.ts` (same cases in `TestOrgDirs` and `orgdirs.test.ts`); the unique names `OrgDirNames` ↔ `rootNames` in `worg/src/newfile.ts` (the new-file folder picker, which reads `/dirs`, not `/orgdirs`)
  - org-edna's words and what each means: `EdnaFinders`/`EdnaActions`/`EdnaConditions` in `internal/common/edna.go` ↔ `vscode-org-everywhere/src/edna-model.ts` (its hover)
  - org-remark positions (code points from 1, end exclusive; Line/Col in code points): `internal/app/orgs/remark.go` ↔ `worg/src/remark.ts` ↔ `vscode-org-everywhere/src/remark-model.ts`
  - kinds of light and their reach: `randgen.LightKinds` (`lights.go`) ↔ `LIGHT_KINDS` in `worg/src/dungeon.ts`; a map's scale for measuring (125 miles across a region, `shores.go`'s scale bar) ↔ `unitOf` in `worg/src/measure.ts`
  - org-recur rules (parse, next date, words, title find/strip/set): `internal/common/recur.go` ↔ `worg/src/recur.ts` ↔ `vscode-org-everywhere/src/recur-model.ts` (same cases in `recur_test.go`, `recur.test.ts`, `recur-model.test.ts`; the TS case tables were generated from the Go one - regenerate rather than hand-edit)
  - clock budget values: `parseBudget` in `clockbudget.go` ↔ `worg/src/clockbudget.ts` ↔ `vscode-org-everywhere/src/clock-budget-model.ts` (`TestParseBudget`, `clockbudget.test.ts`, `clock-budget-model.test.ts`)
  - tables of contents: `internal/app/orgs/toc.go` + `common.TocVisibleTitle`/`TocGhAnchor`/`TocAnchors` ↔ `vscode-org-everywhere/src/toc-model.ts` (one `toc_cases.json`, in `internal/app/orgs/testdata/` and copied to `vscode-org-everywhere/test/fixtures/` - copy it when a case changes); worg asks `/toc/text` instead
  - an org-review delay: `reviewSpanRe`/`reviewSpanOk` in `orgreview.go` ↔ `cadenceOf` in `worg/src/orgreview.ts` and `vscode-org-everywhere/src/org-review-model.ts`
  - what heading is a recipe: `isRecipeSection` in `chef.go` ↔ `isRecipe` in `vscode-org-everywhere/src/chef-model.ts`
  - a forecast what-if line (`scale`/`monthly`/`once`/`stop`, quoting names with spaces or keywords): `ParseForecastAdjust`/`fcWords` in `internal/common/ledger/forecast.go` ↔ `whatIfWord`/`whatIfLine`/`formFromAdjust` in `worg/src/ledgerplan.ts` (the server reads every line; drift shows as a line worg builds being refused, or an edit form filled wrongly)
  - one ledger account and its subaccounts: `accountPattern` in `worg/src/ledger.ts` ↔ `vscode-org-everywhere/src/ledger-model.ts` (the journal itself is read only in Go)
  - the `#+BEGIN: ledger` parameter line (quoted values, a bare key is `t`; written with empty values left out and quoted on a space, tab or quote): `parseDynParamLine`/`dynParams` in `internal/app/orgs/ledgerreport.go` ↔ `parseDynParams`/`dynParamText` in `vscode-org-everywhere/src/ledger-report-model.ts`; which heading is an invoice (its own drawer has `:INVOICE:`): `invoicesIn` in `ledgerinvoice.go` ↔ `invoiceHeadings` there; which tables are budgets (`budget`, `budget-…`, `budget_…`): `reportInputs` ↔ `budgetTables`
  - a journal's layout and line edits in an editor buffer: `SetStatus` (the cleared mark, amount kept on its column), `LayoutOf`, `FormatTxn`'s amount alignment, `InsertAfter`/`Splice` in `internal/common/ledger/write.go` ↔ `setStatus`/`layoutOf`/`alignPosting`/`insertAfter`/`splice` in `vscode-org-everywhere/src/ledger-edit-model.ts` (`TestSetStatus`'s cases are in `ledger-edit-model.test.ts`)
  - the `#+TRACKER:` line's words: `common.ParseTrackerOptions`/`FormatTrackerOptions` ↔ `parseTrackerLine`/`trackerLine` in `worg/src/tracker.ts` ↔ `vscode-org-everywhere/src/tracker-model.ts` (`TestTrackerLineRoundTrip`, `tracker.test.ts`, `tracker-model.test.ts`); `common.Sparkline` ↔ `sparkline` in `tracker-model.ts`
  - canvas geometry and colours (`AutoSides`, `Anchor`, `EdgeCurve`, `GroupOf`, `Place`, preset colours): `internal/common/jcanvas/` ↔ `worg/src/canvas.ts` (one `geom_cases.json`, copied to `worg/src/canvas_cases.json` - copy it when a case changes)
  - drawing names and links: `excalidraw.IsDrawingName`/`PictureBase` and `drawingLinkRe` ↔ `worg/src/excalidraw.ts` ↔ `vscode-org-everywhere/src/excalidraw-model.ts` (`TestNames`, `excalidraw.test.ts`, `excalidraw-model.test.ts`)
  - org-media-note links (`[[video:f.mp4#0:12:30-0:12:45]]`) and which recording a heading is about: `internal/common/medianote.go` (+ `mediaSessionOf`) ↔ `worg/src/medianote.ts` ↔ `vscode-org-everywhere/src/media-note-model.ts`
  - callout types and begin lines: `internal/common/callout.go` ↔ `worg/src/callouts.ts` ↔ `vscode-org-everywhere/src/callouts-model.ts` (one `callout_cases.json` in `internal/common/testdata/`, copied to `worg/src/testdata/` and `vscode-org-everywhere/test/fixtures/`)
  - map coordinates (what a `:LOCATION:` value reads as, written back, pin colours): `internal/common/geo` ↔ `worg/src/mapview.ts` ↔ `vscode-org-everywhere/src/map-model.ts` (one `geo_cases.json` in `internal/common/geo/testdata/`, copied to `worg/src/mapview_cases.json` and `vscode-org-everywhere/test/fixtures/`)
  - free history dates (`:DATE: 44 BC`, `c. 1200`, `1950s`) and axis ticks: `common.ParseTimelineDate`/`TimelineTicks` ↔ `parseHistDate`/`timelineTicks` in `worg/src/orgtimeline.ts` (+ `parseHistDate` in `vscode-org-everywhere/src/timeline-model.ts`)
  - ISBNs: `mediadb.NormISBN` ↔ `normIsbn` in `worg/src/library.ts` and `vscode-org-everywhere/src/library-model.ts`
  - a pasted url, and where a paste is left alone: `common.IsWebUrl` ↔ `pastedUrl`/`titleablePlace` in `worg/src/linktitle.ts` and `vscode-org-everywhere/src/link-title-model.ts` (which also copies `OrgLinkText`)
  - what a url's path says it is (picture, no extension, other): `localImagesUrlKind` ↔ `urlKind` in `worg/src/localimages.ts` and `vscode-org-everywhere/src/local-images-model.ts`
  - the file editor's keyword changes (CLOSED, the state log line, repeaters `+`/`++`/`.+`, LAST_REPEAT, REPEAT_TO_STATE, the log settings): `applyStatusChange` and its helpers in `internal/app/orgs/logbook.go` (+ recur.go's `recurPlanning`, checklistreset.go) ↔ `worg/src/orgrepeat.ts` (same cases in `logbook_test.go`, `TestRecurOnDone`, `TestChecklistResetOnRepeat` and `orgrepeat.test.ts`); clock lines (format, placement, indent): `clockLine`/`ownBodyIndent`/`writeClockLine` in `clock.go` and `recapOpenClockRe` ↔ `worg/src/orgclock.ts` (`TestClockLinePlacement`, `orgclock.test.ts`)
  - formula references to rules (`@I`, `@-I`, `@I+2`, `@III-1`) and row-only ranges (`@2..@-1` = this column): `resolveHlineRefs`/`rowOnlyRangeInColumn` in `internal/app/orgs/tablerefs.go` ↔ `ruleRow` in `worg/src/orgtable.ts` (same cases in `tablerefs_test.go` and `orgtable.test.ts`); renumbering formulas when rows or columns change: `worg/src/tblfmshift.ts` ↔ `vscode-org-everywhere/src/tables/tblfmshift.ts` (a verbatim copy - `cp`, don't edit)
  - which rows of a table are its footer (one or two rows after the last of two or more rules - a total): `fixedRows` in `worg/src/sheetops.ts` (filters never hide or list them) ↔ the footer in `pivotOf` (`internal/app/orgs/pivot.go`, a pivot never counts them); the least-squares line: `fit(…, 'linear')` in `worg/src/chartstats.ts` ↔ `linearFit` in `tablefuncs_stats.go` (same pairs in `chartstats.test.ts` and `TestFitsAndSpark`); a `#+PLOT:` error column `deps:(2±3)`: `parsePlot` in `worg/src/orgplot.ts` ↔ `plotErrRe` in `plot.go`
  - org table editing (alignment, number columns, `<l>/<r>/<c>/<N>` cookies, wide characters, where TAB/S-TAB/RET go and what they add, `=expr` in a cell becoming a formula, sorting within rules): `worg/src/tableedit.ts` ↔ `vscode-org-everywhere/src/tables/model.ts` + `commands.ts` + `formulas.ts` (same scenarios in `tableedit.test.ts` and `test/tables*.test.ts`)
  - editor completion contexts (where it pops up; TODO, tag, property rules; org-recur typing; footnote labels): `completionSpot`/`typingRecur` in `worg/src/orgcomplete.ts` ↔ `vscode-org-everywhere/src/completion.ts`, `recur-model.ts`, `footnotes-model.ts`; footnote references: `orgfootnotes.ts` ↔ `footnotes-model.ts` ↔ the highlighter's `FOOTNOTE` in `OrgSource.tsx`
  - setting a heading's tags (end column kept, gap, cleaning; `{ }` exclusive sets): `setTagsLine`/`exclusiveTags` in `worg/src/orgtags.ts` ↔ `setHeadline` (`headingparts.go`) and `parseTagDefs`/`exclusiveTags` (`tagdefs.go`); the link to a heading (ID, else CUSTOM_ID, else title): `storeLinkFor` in `worg/src/orglinks.ts` ↔ `linkToHeading` in `vscode-org-everywhere/src/links/model.ts`
  - which line runs in the editor: `runnableAt`/`runnables` in `worg/src/editrun.ts` ↔ `babelItems` (babelexec.go) + `findDynBlocks` (dynblock.go). The server decides; drift only shows as a ▶ Run the server answers with "nothing to run"
  - emphasis boundaries for the editor's toggle: `PRE`/`POST` in `worg/src/orgmarkup.ts` ↔ the highlighter's `EMPH` in `worg/src/components/OrgSource.tsx` (so a span is unwrapped exactly when it is shown as emphasis)
  - the maths snippet engine, table format and maths scanner: `internal/common/latexsuite.go` ↔ `worg/src/latexsuite.ts` ↔ `vscode-org-everywhere/src/latex-suite-model.ts` (a verbatim copy of worg's - `cp`, don't edit); the built-in snippets `internal/common/latexsnippets.org` and its two JSON copies (`TestLatexBuiltinCopies`; `LATEX_SNIPPETS_WRITE=1` rewrites them)

### Where the rest of the notes live

Feature notes sit in `CLAUDE.md` files beside the code and load when you work there:

- `cmd/oc/commands/CLAUDE.md`: the CLI commands (`cmd/oc/commands`)
- `cmd/oc/commands/capture/CLAUDE.md`: `orgs cap`
- `cmd/oc/commands/habits/CLAUDE.md`: `orgs habits`
- `cmd/oc/commands/mcp/CLAUDE.md`: `orgs mcp`
- `cmd/oc/commands/lsp/CLAUDE.md`: `orgs lsp`, the language server (buffer edits through `/lsp/date`, `/lsp/run`)
- `cmd/oc/commands/orghl/CLAUDE.md`: `orghl`
- `cmd/oc/commands/pres/CLAUDE.md`: `orgs pres`, the terminal slideshow
- `cmd/oc/commands/drill/CLAUDE.md`: `orgs drill`, flashcards in the terminal
- `cmd/oc/commands/snip/CLAUDE.md`: `orgs snip`, command-line snippets (pet over source blocks)
- `docs/claude/worg.md`: the worg frontend
- `docs/claude/mobile.md`: the phone app (`mobile/`, served at `/m/`), its server half (`/changes`, `/mobile/*`), Web Push and `orgs pair`
- `internal/app/orgs/CLAUDE.md`: the server (`internal/app/orgs`)
- `internal/app/orgs/plugs/html/CLAUDE.md`: the html exporter
- `internal/app/orgs/plugs/slides/CLAUDE.md`: the presentation exporters
- `internal/app/orgs/plugs/beamer/CLAUDE.md`: the LaTeX Beamer exporter
- `internal/app/orgs/plugs/typst/CLAUDE.md`: the Typst exporter
- `internal/common/dnd/CLAUDE.md`: the D&D module
- `internal/common/daggerheart/CLAUDE.md`: other games: `#+RULESET:` and which game a file is, and Daggerheart end to end
- `internal/common/pf2e/CLAUDE.md`: Pathfinder 2e end to end (data from Foundry's packs, builder, sheet, creatures, encounters, treasure)
- `internal/common/cosmere/CLAUDE.md`: the Cosmere RPG (Stormlight and Mistborn) end to end: settings, data and copyright, builder, sheet, rests, the turn tracker, adversaries
- `internal/common/brp/CLAUDE.md`, `internal/common/fate/CLAUDE.md`, `internal/common/bitd/CLAUDE.md`: Basic Roleplaying (ORC), Fate Core (CC-BY SRD) and Blades in the Dark (CC-BY SRD; our own archetypes and crews, none of the book's playbooks or city). These three register through `registerGame` (`internal/app/orgs/ttrpggames.go`) instead of a case in each shared handler
- `templates/CLAUDE.md`: the html templates and documentation themes, and the static site themes
- `docs/claude/bug-history.md`: what broke while building each feature, and how it was fixed

### Top-level layout

- `cmd/orgs/main.go` — entry point for server and CLI. Builds a `commands.Core`, then routes to a subcommand from `commands.CmdRegistry` or (via `serve`) calls `orgs.StartServer`.
- `cmd/oc/commands/` — one subpackage per CLI subcommand. `commands.go` defines the `Cmd` interface, `Core` (wraps a `common.Rest` client), `CmdRegistry`, and the generic `SendReceiveGet` / `SendReceivePost` helpers.
- `cmd/oc/commands/all/all.go` — blank-imports every command package so `init()` registers it. **New commands must be added here or they are unreachable at runtime.**
- `internal/app/orgs/` — the server: REST handlers (`rest.go`), auth (`auth.go`, `jwt.go`, `user.go`), in-memory org DB (`orgdb.go`), capture/refile/archive/clock logic, settings, server-side plugin host.
- `internal/app/orgs/plugs/` — server plugins (exporters, pollers, updaters) like `html`, `revealjs`, `latex`, `jira`, `todoist`, `googlecal`, `notify`; each self-registers in `init()`.
- `internal/app/orgs/plugs/all/all.go` — blank-imports every server plugin, same reason.
- `internal/common/` — shared client/server code: `restclient.go` (`RestGet[T]` / `RestPost[T]`), `serversettings.go`, `plugs.go` (`Exporter` / `Poller` / `Updater` interfaces and `PluginManager`), wire data types.
- `internal/templates/` — pongo2 template manager for exporters and capture templates. `values.go` is the one list of names every template answers (`{{date}}`, `{{today}}`, `{{week_start}}`, `{{uuid}}`…): file templates get them from `standardContext`, capture templates through `common.CapAutoValue`. Add a name there, not in either caller. Standard values are marked safe, so `<…>` timestamps aren't html-escaped.
- `internal/common/mdorg/`, `todotxt/`, `ical/` — markdown (and vaults of markdown notes), todo.txt and iCalendar, read and (for the last two) written. Pure packages, used by `orgs import` on the client and by the `todotxt`/`ics` exporters on the server, so a round trip is read by the rules it was written by.
- `internal/common/mapgen/` — map generators for the tabletop tools: a region (mapgen4's way, or inked like Perilous Shores), a world on hexes (hexgen's), a town and a village (watabou's city and village generators', drawn as SVG with shared roofs, trees, mills, boats and carts in `decor.go`). Pure: params in, picture out. Notes in `docs/claude/worg.md` (Generated maps).
- `internal/orgdate/` — reads a date the way a person types it (`tomorrow`, `+2w`, `fri 14:00`). Shared by `orgs sched`/`deadline`/`close` (through `commands.ParseDate`) and the template function `when()`, so the two can't disagree.
- `templates/`, `web/`, `webfonts/` — static assets served by the HTTP file server beside the REST API.
- `mobile/` — the phone app: plain ES modules and a service worker, no build step, embedded and served at `/m/` (notes in `docs/claude/mobile.md`).

### Server request flow

1. `orgs serve` calls `orgs.StartServer(sets *common.ServerSettings)` in `internal/app/orgs/serve.go`.
2. It creates a `mux.Router`, calls `RestApi(router)` in `rest.go`, mounts static directories (`/images`, `/orgimages`, `/orgfonts`, `/`), starts background plugins (`startPlugins`), and listens on HTTP and/or HTTPS per config.
3. `RestApi` registers `POST /login` as the only **public** route; everything else is under a subrouter using the `authenticate` middleware from `auth.go`.
4. `authenticate` accepts an `Authorization: Bearer <token>` header **or** an `orgstoken` cookie. Tokens are JWE-encrypted JWS (`jwt.go`): HS256-signed with `OrgJWS`, PBES2-encrypted with `OrgJWE` from server settings, expiring after `server.tokenExpiry` (a duration, `d`/`w` allowed; default 1h). Not to be confused with the top-level `tokenExpiry:` the CLI writes beside `token:` - that is when the stored token runs out. The CLI writes those two with `commands.SetTopLevelYaml`, which matches only unindented keys (a trimmed match used to overwrite `server.tokenExpiry` and break the yaml).
   - **Refresh window.** A token carries `rfx` (`Claims.RefreshUntil`), now + `server.refreshExpiry` (default 30d, `0` for none). `POST /refresh` is a public route that checks the token itself (`ValidateRefreshToken`) and takes one past its expiry until `rfx`; each renewal slides the window. The CLI renews before every command that talks to the server (`refreshToken` in `cmd/orgs/main.go`), so only 30 idle days need a new login. A token from before the window existed renews only while still good.
   - **`LocalToken`** (localtoken.go) mints a token from the yaml's own `orgJWS`/`orgJWE` for a localhost server. `Config.serverKeysFromFile` says the keys came from the file: `Defaults()` gives every config random ones, and a client-only yaml used to mint undecryptable tokens with them (and skip the renewal).
5. Handlers in `rest.go` typically unmarshal JSON into a `common.*` type, delegate to `orgdb.go` / `capture.go` / `refile.go` / etc., and JSON-encode the result.

### CLI subcommand pattern

Every CLI subcommand is a small package implementing:

```go
type Cmd interface {
    StartPlugin(manager *common.PluginManager)
    Unmarshal(unmarshal func(interface{}) error) error
    Exec(core *Core)
    SetupParameters(*flag.FlagSet)
}
```

`init()` calls `commands.AddCmd("name", "usage", factory)`. `main.go`:

1. Parses global flags, loads config, builds `commands.Core` with `core.Rest.Url = Conf().Url`.
2. Expands aliases from YAML.
3. Finds the entry in `CmdRegistry`, lets its `flag.FlagSet` parse the remaining args, calls `Exec(core)`.

Helpers in `cmd/oc/commands/commands.go` for use inside `Exec`:

- `SendReceiveGet[RESP](core, "path", params, &resp)` — wraps `common.RestGet`.
- `SendReceivePost[REQ, RESP](core, "path", &req, &resp)` — wraps `common.RestPost`.
- `core.Rest.Header` carries `Authorization: Bearer`; `login` POSTs to `/login`, saves the token to the YAML (`token:`) and prints it; later runs auto-load it.
- `core.ConfigFile` is the active config path, so commands can read/update it without importing `internal/app/orgs`.
- `core.LaunchEditor(filename, line)` opens the editor configured by `editorTemplate`.

**Import cycle constraint**: packages under `cmd/oc/commands/` **cannot** import `internal/app/orgs`, because it imports `cmd/oc/commands/all` (which blank-imports every command). Use only `cmd/oc/commands` and `internal/common`; pass config values through `Core` fields set in `main.go`.

Adding a CLI command: create `cmd/oc/commands/<name>/<name>.go`, implement the interface, register in `init()`, **and add the blank import to `cmd/oc/commands/all/all.go`**. `go build ./...` from the repo root verifies it links.

### Every command's four flags, and where they come from

`-json`, `-format`, `-dry-run` and `-no-color` are registered by no command. `Config.AddCommands` (`settings.go`) calls `commands.AddGlobalFlags` on each flag set **after** `SetupParameters`, and it only defines names still free. So a command's own meaning wins: the dnd client keeps its own `-json` (a saved D&D Beyond payload) and `-format` (html/latex/pdf).

`cmd/oc/commands/output.go`:

- **`Render(rows, plain)` / `RenderOne(row, plain)`** replace a command's own printing: `-json` marshals; `-format` runs a Go `text/template` per row (funcs `base`, `dir`, `upper`, `lower`, `trim`, `join`, `cut`, `pad`, `prop` - the last reads a heading's `Props` map); neither runs `plain()`.
- **`Machine()`** = a program, not a person, is reading. Check before opening an fzf chooser or survey prompt; refuse rather than block on an unanswerable question.
- **`Colour()`** = a terminal, and not `-no-color`, not `NO_COLOR`, not `Machine()`. `C(code)` returns the escape or `""`, so callers concatenate without branching.
- **`Fail`** reports an error as a `{Ok, Msg}` object under `-json`, else a stderr line.

`-dry-run` is handled in **`SendReceivePost`** (prints method, path, body to stderr and returns), so no command can forget it. `SendReceivePostErr` returns `ErrDryRun`: treat as "nothing happened", not failure. Non-POST writes (exporter writing on the server's disk, local file write, running a source block) call `Wrote(what, detail)` explicitly.

This depended on (see **Traps: stdout is the answer**):

1. `logToFile` in `cmd/orgs/main.go`, `RestGet`'s unmarshal complaint and the missing-config-file message in `settings.go` all write to stderr (`logToFile` once used `io.MultiWriter(os.Stdout, f)`, breaking `-json | jq` and `orgs mcp`).
2. **`FreeArgs`/`FreeText`** re-run the parse after taking each word off, because Go's `flag` stops at the first non-flag (so `orgs search 'IsTask()' -json` used to treat `-json` as a query word). Used by `search`, `find`, `links`, `export`, `tui`, `code`, `rec`. Rule: flags and words may come in any order.

### Running without a server: `-local`

`orgs -local <command>` (implied by `orgs -orgdir ./notes <command>`) runs the server in-process for one command - for git hooks (`orgs agenda`), CI (`orgs fmt -check`), ssh with no daemon. Port 0 (kernel-assigned), auth off, readiness polled. Required fixes:

1. `orgs serve` with `allowHttps: false` exited immediately (the https listener was what held `StartServer` open). It now waits on a signal, which is also the only path where `StopWhisper` and `stopPlugins` run.
2. ~300 diagnostic `fmt.Printf` calls in server and plugins went to stdout, which `-local` shares with the command (`WATCHING:`, `PLUGIN START:` spliced into json). All go to stderr now (see **Traps: stdout is the answer**).

### Server-side plugins

Plugins implement `Exporter`, `Poller` or `Updater` from `internal/common/plugs.go` and register in `init()`. They are instantiated from YAML `server.exporters`, `server.plugins`, `server.updaters`, and started by `ParseConfig` via `pd.Plugin.Startup(...)`. A new plugin package must be blank-imported in `internal/app/orgs/plugs/all/all.go` to be reachable from YAML.

The `PluginManager` passed to plugins carries the shared templates, filter map, tag groups, org directories, and a cached password helper that can read the OS keyring.

### Filters and tag groups

`Filters` and `TagGroups` in the YAML are macro-like helpers referenced by queries. `AddInternalFilters` / `AddInternalTagGroups` in `settings.go` seed a default set (`AllTasks`, `HomeTasks`, `WorkTasks`, `WorkProjects`, `PERSONAL`, `HOME`, `WORK`) unless `noInternalFilters` / `noInternalTagGroups` is set. Queries reference filters using `{{ FilterName }}` handlebars-style substitution.

### Documentation extraction (SDOC / EDOC)

`cmd/docex` extracts comment blocks fenced with `SDOC: <section>` and `EDOC` in the Go sources into Org documentation. Preserve the markers and section names when editing such comments; the doc build depends on them. The reading is `internal/docex` (cmd/docex is its flags), shared with **`docex -bundle`**, which writes `cmd/oc/commands/help/docs.json`: what `orgs help <cmd>` and `orgs help -man` show beside a command's flags (guide headings naming `=orgs NAME=`, `SDOC: Commands` sections, the `//<tab>orgs …` usage lines above a command package's imports, the Querying section and its `- *Name* - …` function lines). **Editing any SDOC block, guide or command header means `go generate ./cmd/oc/commands/help/`** - `TestDocsBundleIsCurrent` fails until then, and `TestQueryFunctionsDocumented` (internal/app/orgs) fails for a query function with no reference line.

It also merges the hand-written guides in `docs/*.org` (not subdirectories; `-guides` changes the directory, `-guides -` turns it off). Each guide names its section with `#+DOC_SECTION: Tables` (`::` nests, as SDOC does), goes first in that section under its `#+TITLE`, and has its headings pushed down to fit. A guide with no `#+DOC_SECTION` becomes its own top-level section. `docs/overview.org` is the `-start` intro instead. Build with `tools/builddocs.sh`, which also exports `docs/docs.html` (the published page) through an in-process server with a throwaway config and `export -rel`, so its pictures are `images/x.png` beside it.

**Do not run `gofmt` on a file whose SDOC block sits directly above a declaration** (all the `/dnd/*` and `/records/*` endpoint files). Go 1.19+ reformats doc comments: re-indents the block, turns `* Heading` into `- Heading`, and reflows org tables. Two breakages are invisible in a diff, because `docex` matches both markers as whole lines:

- `/* SDOC: API` becomes `/*` on one line and `SDOC: API` on the next, and the block is **not extracted at all**;
- `EDOC */` becomes `EDOC` and `*/`, and the block **runs on** into whatever follows.

Checks: `grep -c '/\* SDOC' file.go` and `grep -c 'EDOC \*/' file.go` should be equal and match the block count. The real check is building and diffing the output: `go build -o /tmp/docex ./cmd/docex && /tmp/docex -src . -out /tmp/docs.org`. A block separated from the next declaration by a blank line (those above `import` in `internal/common/dnd/`) is left alone. Use `go build ./...` and `go vet ./...` as health checks, not `gofmt`.
