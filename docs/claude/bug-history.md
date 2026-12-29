# Bugs found while building orgs

History moved out of `CLAUDE.md`. Each section names the CLAUDE.md section it came from. The rules these bugs taught are still in CLAUDE.md.

## `orgs help`, and the commands that need no server

While in there: **the dispatch loop in `main.go` did not stop at the command it
found.** It walked `CmdRegistry` in map order mutating `args` as it went, so a
command whose *argument* was another command's name ran both, in whichever order
the map felt like that run - `orgs __complete tag ''` ran the completion and then
`orgs tag`.

## The commands that were endpoints with nobody to call them

Four bugs surfaced while building these, all of them silent and none of them new:

1. **`collectBlocks` in the tangler matched `case org.Block`**, and the parser
   only ever produces `*org.Block` - so no block was ever collected and tangling
   any file answered "nothing to tangle" however many `:tangle` headers it had.
   `/tangle` had never worked. The same pointer trap as `*org.Headline`.
2. **`ChangeBody` deleted every child heading.** Its loop preserved
   `case org.Headline`, which never fires, so appending one line of note to a
   project heading took the project's tasks with it and answered
   `{"status":true}`. It dropped the planning line too, since SCHEDULED/DEADLINE
   are SDC children.
3. **`IsBlockedProject` returned the opposite of its name** - `childHasNext`, so
   it answered true for exactly the projects that were *not* blocked. docs.org
   has always described it correctly ("DOES NOT have a child marked NEXT"). It
   also required an argument it never read, so `IsBlockedProject()`, which is how
   the documentation writes it, panicked.
4. **`/hash/{hash}` failed on a server that had not answered a query yet.**
   Sections are registered into `ByHash` lazily, as queries walk them, so on a
   freshly started server the index is empty and every hash lookup answered "no
   heading with that hash" - which reads like a stale hash rather than an empty
   index. `FindByHash` now builds the index on a miss and caches it against
   `ReloadIndex`, like the link and record indexes. This is why
   `orgs search … | orgs tag +x -` failed under `-local`, which is a fresh
   server by definition, and it was the same for worg and `orgs mcp` against a
   server that had just started.
5. **go-org could not parse a repeater on a planning line.** `CompileSDCRe` built
   its regex with `nocookie`, which wanted the closing bracket immediately after
   the day - so `SCHEDULED: <2026-09-28 Mon .+2d>` did not match the
   planning-line pattern at all: **every habit's schedule was invisible**, the
   date never reached `Headline.Scheduled`, and the line was re-parsed as body
   text. `ToDate` then dropped the cookie on the way out, so even a parsed
   repeater was lost on the next write. Both fixed in the go-org checkout the
   `replace` directive points at, pinned by `TestSDCKeepsItsCookie`.

## The links pane

While building it: **go-org gives every inline node the position of the node it was parsed in**, so two links in a two-line paragraph both claimed the first line. `fixLinkLines` in `links.go` now finds each link's real line in the file — in document order, with a cursor that never goes backwards (so the same url twice resolves to the first occurrence and then the second), starting from the parser's row, which is right or early but never late. A link it cannot place keeps the row it had. This was wrong everywhere the line was used: the links tab, `orgs links`, the editor jump. The pane drawing the file around the link is only where it became visible.

## What DONE does

Four bugs surfaced building this, all silent, none of them new, and the first
three in the vendored go-org:

1. **`trimFastTags` only stripped a three-character cookie.** `TODO(t)` worked;
   `NEXT(n!)` and `WAITING(w@/!)` - org's own logging notation, and the reason
   cookies matter here at all - were left on the keyword. Since keywords are
   matched on a headline by literal prefix, `* NEXT Write the thing` came out
   with **no keyword at all**, titled "NEXT Write the thing": not a task, not
   findable by keyword, never in an agenda. Every file using the notation the org
   manual documents was affected. `ParseTodoStates` had the same bug on its own
   side, so `/status` offered `NEXT(n!)` as a keyword to write.
2. **Only one planning keyword per line was read.** Org keeps all of a heading's
   planning on one line, and `DEADLINE: <...> SCHEDULED: <...>` - which Emacs
   writes whenever a heading has both - lost the deadline entirely. So did
   `CLOSED: [...] DEADLINE: <...>`, which is what stamping CLOSED produces. One
   line in is still one line out (`SDC.Others`), or the first rewrite would split
   every done heading in the file.
3. **A habit's `.+1d/3d` did not parse.** org-habit's slack half was absent from
   the cookie pattern, so the whole timestamp failed to match: the planning line
   was re-read as body text and the heading came back with `Scheduled` nil - the
   same silence `CompileSDCRe` used to produce for a plain repeater. Orgs' own
   timestamp pattern in `logbook.go` had to learn it too, where the symptom was a
   habit that never repeated. Fixing the parse meant also writing the slack half
   back, or it would have introduced the data loss it removed.
4. **`parseHabitCompletions` matched `org.Drawer`**, and the parser only ever
   produces `*org.Drawer` - the same pointer trap as `*org.Headline` - so the
   loop never fired and every habit came back with no completions whatever was in
   its logbook. It also looked only for `LOGBOOK`, which is wrong for anybody who
   pointed the drawer elsewhere.

On the real corpus (541 files, 7,187 headings) the three parser changes make
**zero** difference - they only widen what parses - which is how they were
checked: the same walk under both versions, diffed.

## A file that is a D&D book

Getting the example file (`dnd_pdf_example.org`) to compile needed four fixes in the latex exporter, all of which were breaking every dndbook export, not just this one:

1. **`MakeTemplateRegistry`'s parameters were the wrong way round.** The one caller passes (class, default) and the signature said (default, class), so a dndbook document read `book_templates.yaml` *first* and its own file second. Nothing failed outright, because the generic file has a worse answer for everything the class defines - tables came out as plain `tabular`s in a class whose whole point is that they should not.
2. **A dndbook table is a `DndTable`.** The writer already built the column spec out of tabularx's `X` columns for this class, which mean nothing to a `tabular` - `\begin{tabular}{ XXX }` is an "Empty preamble" error. `dndbook_templates.yaml` now carries the `default` table template that wraps them in `DndTable`, and drops the `|---+---|` rule rather than turning it into an `\hline`, because that environment draws its own header.
3. **`\par` inside a macro argument ends the run.** The paragraph template writes `\par` before every paragraph and the writer has always had a `docclass != "dndbook"` guard saying this class should not get it - a guard that could never fire, because the template always won over the branch holding it. The class now has its own paragraph template, and `MONSTERTYPE`'s content is squeezed to one line (`oneLine`), because `\DndMonsterType` is not `\long`.
4. **pongo2 escapes for html unless told not to.** Every latex template is now rendered inside `{% autoescape off %}` (`OrgLatexWriter.render`). An apostrophe arriving as `&#39;` is not cosmetic: `&` is LaTeX's column separator, so a monster whose text mentions "the creature's turn" ends the run with "Misplaced alignment tab character &". Saying it once there beats `| safe` on every value of every template, which is what the dnd templates were quietly relying on somebody to remember.

## The three documentation themes

While building them: **`#+TITLE:` had never reached the html template.**
`ExportToString` wrote it into the caller's `props` map and the template
is rendered from `self.Props`, so every exported page was titled
"Schedule" - `ValidateMap`'s default, and a leftover from the agenda. It
is now set on `self.Props` on every export (the exporter is shared between
requests, so a title set only when a file names one would keep the last
page's), and a file naming no title is named **after itself** rather than
after the agenda. That matters more here than elsewhere: in these two
themes the title is the name at the head of the rail.

## The `docs` theme

Two things the theme needed from the exporter, and both were bugs on their
own:

- **`HighlightCodeBlock` threw the block's language away.** It wrote
  `<pre><code  >` whatever the block declared, so highlight.js guessed from
  the text - and a short block of json guesses css as readily as json. The
  class is written now (`language-<lang>`), and the docs page maps the aliases
  org uses (`sh`, `emacs-lisp`) and calls a language hljs has never heard of
  `plaintext` rather than letting it guess. It also registers a small `org`
  grammar, since nineteen blocks in docs.org are org and hljs has no org.
- **`#+HTML_HIGHLIGHT_STYLE:` had never worked.** `ExportToString` wrote the
  value to `hljsstyle`; every template reads `hljs_style`. Worse, writing the
  first key stopped `ValidateMap` filling in the second, so a file naming its
  own highlight style came out with **no** stylesheet rather than the wrong
  one. `hljs_style_default` was added beside it so a theme can tell "nobody
  asked" from "this one was asked for" - the docs theme loads github and
  github-dark together and switches them with the page, and gets out of the
  way entirely when the file named one.

## The search tab's file affordances

While in there: the Headline column's sort arrow was sorting on `id`, which a search row does not have, so every comparison came out equal and `stableSort` kept the order it was given — the arrow turned round and nothing moved. It sorts on `Headline` now.

## Pictures: pasting one, and filing a chart

Two things in the html exporter were wrong and are fixed here, both surfaced by this:

1. `WriteRegularLink` chopped a fixed seven characters off `l.URL` assuming `file://`. Org writes `file:path` too - and that is what a link somebody typed looks like - so `file:images/x.png` became `ages/x.png`. It reads the target properly now.
2. The default branch built `http://localhost:<port>/images/...`. That works on the machine running the server and nowhere else, which now matters: there is a QR code for opening worg on a phone. A page this server rendered and is about to serve gets a path of its own. The `filelinks;`, `httpslinks;` and `httplinks;` opts are unchanged - they are for a file on disk and for vscode.

## Gantt charts

Everything a gantt client *changes* goes through endpoints that already existed (`/headline/change`, `/date/change`, `/property`, `/status/change`, `/delete`), which is why three bugs in those surfaced while building it and are fixed here:

1. `subtreeEndRow` in `refile.go` - `Headline.GetEnd()` under-reports for a heading whose body is only a planning line and a property drawer, because go-org keeps the drawer in `Headline.Properties` rather than among the body nodes it measures. `/delete` left the drawer behind, orphaned under the parent, and `/gantt/add` wrote new tasks *into* the last child, between its date and its drawer. Both now take the end of the subtree off the file's own lines - the next heading at the same level or above - and that only ever extends the range go-org gives, never shrinks it.
2. `SetProperty` in `todo.go` - writing a property with an **empty value now removes it** (and the drawer with it, when it was the last one) rather than leaving `:AFTER:` sitting there with nothing after it. Undo writes the old value back, and for a property that was not there before, the old value is nothing.
3. `noAuthUser` in `auth.go` - with `noAuth: true` the authenticate middleware was skipped entirely, so no username reached the per-user endpoints and stored queries, kanban boards and capture templates all answered 401. There is now a middleware either way, and with authentication off everything is done as `local`.

4. `ChangeDate` (`/date/change`, now `datechange.go`) - every bar drag rewrote the whole file through `WriteOutOrgFile` (drawers re-indented, tags realigned) **and put the planning line below the property drawer**, where org no longer reads it as planning. It also found the heading with a bare `ByHash` read: after a property write had shifted the file's lines, dragging one bar moved *another* heading's SCHEDULED, and the write said Ok. It is a line edit of the heading's own lines now, found through `FindByHash`, and a failure answers `Ok: false` with a message instead of an empty `{}` (the handler used to json-encode the `error` value, which has no fields). `datechange_test.go` pins it. The same pass found `setMarkerDate` checking for a drawer opening before a drawer end - `:END:` matches the opening pattern too, so a heading's own stamp after any drawer was never found and a second one was added.

## Moving headings: refile, copy and archive

Building it surfaced three pre-existing bugs, all of which were corrupting files through the *old* `/refile` endpoint long before any of this existed. `internal/app/orgs/refile_test.go` pins all three:

1. **`formatHeading` wrote a subtree once per level.** It recursed over `sec.Children` on top of the recursion `WriteHeadline` already does (`WriteNodesLB(1, w, h.Children...)`, and a headline's children include the headlines nested in it). Refiling a heading with a child and a grandchild wrote the child twice and the grandchild three times. The recursion is gone.
2. **The delete was measured against the file as it was before the insert.** `DeleteTree` re-reads the file - which `InsertSection` has just rewritten - but took its rows and its level off the parse tree beforehand. Two things had moved: every row below the insertion point, and the source's own `Headline.Lvl`, because `formatHeadingAt` calls `fixUpLevel` on a `CopySection` that *shares* the `*org.Headline` (it has to - the headlines nested in `Headline.Children` are those same pointers, which is what makes renumbering the subtree for writing work at all). `subtreeEndRow` then walked forward to the next heading at the *destination's* depth and ran straight through the source's siblings. Refiling `Alpha` out of `Projects/Kitchen` up into `Inbox` deleted `Kitchen`, `Gamma` and `Gamma child` with it and reported success. `Refile` now reloads the source file and finds the heading again by its outline path before deleting it, which answers the rows and the level at once.
3. **Archive had never worked.** `FindArchiveTarget` built a target of type `"file+heading"`; `GetFromTarget` only knows `"file+headline"`. One word.

## `orgs kanban`

Building the terminal board turned up three things:

1. **Clocking back in straight after clocking out failed** with "could not convert target". `GetFromTarget`'s `hash` case read the raw `ByHash` map, which fills lazily and is dropped for a file when it is written - and clocking out had just written a `CLOCK:` line into it. It goes through `FindByHash` now, which builds the index on a miss (see **Traps: hashes**). Anything addressing a heading by `Type: "hash"` through `GetFromTarget` (clock in, refile's old target form) had the same window.
2. **worg's kanban never shows which card is clocked after a reload**: it reads `Target.Hash` off `/clock`, but the server keeps the clock as `file+olp` (`ConvertTargetToOlp`) and `common.Target` has no `Hash`. `orgs kanban` matches the file and the last step of the outline path. Not fixed in worg yet.
3. **Dropping a card on a keyword column whose name came from the server's states fails for a file with its own spelling** (`INPROGRESS` against `#+TODO: … IN-PROGRESS`). The column already knows the other spelling as an alias; `orgs kanban` writes whichever the heading's file takes. worg still writes the column's value.

## `orgs cols`

Building the terminal column view found every edit but one silently doing nothing straight after another edit:

1. **`RenameHeadline` answered `Ok: true` and changed nothing.** It looked the hash up in the raw `ByHash` map, which is dropped for a file when the file is written - so after a keyword change, a rename of the same heading missed - and `didWrite` started out `true`, so the miss was reported as success. When it did find the heading it rewrote the whole document through `WriteOutOrgFile`. It is now a line edit of the headline alone (`setHeadlineTitle`, a sibling of `setHeadlineParts`, pinned by `TestSetHeadlineTitle`), found through `FindByHash`, with a message when it fails. worg's column view and `orgs rename` used the same endpoint.
2. **Seventeen handlers read `GetDb().ByHash[...]` directly** (gantt add, checklist, image paste, records, voice append, tags, status lists, logbook...), each with the same window after a write - `POST /gantt/add` with `AfterHash` refused "no heading with that hash to go after" for the heading just written. All go through `FindByHash` now.
3. **Line edits answered before the database had the new lines.** `writeLines` and `insertLinesAt` wrote the file and left reading it back to the file watcher, so a client that asked again at once (the column view does, to show the rollups) could get the old parse: a rename drew the old title over a file that had the new one. `writeLines` reloads a file the database knows before returning, and `insertLinesAt` goes through it.

## The orgextended gap pass (2026-10-04)

Porting OrgExtended's missing features (dynamic blocks, babel results and calls, ledgers and pictures, csv import, archive-all-done, the Trello poller, pandoc) turned up these:

1. **The dynamic block writer rewrote the whole file.** `ExecBlock`'s `DYN` branch put the clock table into the parsed block and called `WriteOutOrgFile` (see **Traps: line edits**). Dynamic blocks are now `dynblock.go`, a line splice between `#+BEGIN:` and `#+END:`; `/execb` goes through it.
2. **Clock ranges were wrong two ways.** `ParseBlock`'s `thismonth` started at `time.Date(y, m, 0)` - the last day of the *previous* month - and go-org's `OrgDate.DateTimeInRange` is `start <= d && (HasEnd() || d <= end)`, true for anything after the start whenever there is an end. So `orgs clocktable -block lastweek` counted every clock since the start of last week. Ranges are `clockBlockRange` now (half-open, Monday weeks, org's full `:block` grammar) and clocks are clipped to them (`clockMinsIn`); pinned by `TestClockRangesAreOrgs`. `DateTimeInRange` itself is still wrong in go-org; nothing in orgs calls it any more.
3. **Nothing wrote `#+RESULTS:`.** `/code/run` only ever answered; a result never reached the file. Results are written by `writeBlockResult`/`placeResult`. The first version found the end of an existing result by running to the next blank line, so a paragraph written straight under `: two` was deleted on the second run; `resultExtent` ends a result where its element ends (fixed-width lines, a table, a list, a link).
4. **Babel's variable tables were a package-level map** (`varTables`), reset by every run - so a variable naming another block, which is run first, would have wiped the caller's tables. Bindings take their rows as an argument now.
5. **A `:file` was relative to the server's working directory twice.** The program runs in the org file's directory with `cmd.Dir`, and `ditaa in pics/box.png` from there (under `-orgdir ./notes`) looked for `notes/notes/pics`. Paths given to a program are made absolute first.
6. **`orgs archive` with several headings sent one request per hash**, the exact failure `/move`'s batch exists for (see **Traps: hashes**). It sends one `/move` now; `orgs rm` deletes bottom-up, which leaves the hashes above each deletion alone.
7. **The archive file landed in the wrong directory** for a file loaded by a relative name: `%s` in `%s_archive::` was filled in with the whole path and joined to the org directory again (`arch/arch/a.org_archive`). It is the file's base name now, resolved beside the file, as org does; `TestTheArchiveFileIsBesideItsFile`.
8. **`IsPartOfProject()` panicked** on `args[0]` when called without its (optional) argument, so the query answered nothing - the same bug `IsBlockedProject` had.
9. **`ExportToString` replaced every exporter error with "is it set up in the config file?"**, sending people to their yaml for errors in their document. It reports the exporter's own reason now, and the config hint only when no exporter had the name.

## Reported server bugs (2026-10-10)

1. **An untitled heading hung `/gantt/tasks`.** go-org hashes headings with one running SHA-1 fed each title in document order (`org/headline.go`), so a heading with an empty title (`** TODO` and nothing else - the `project.tpl` new-file template has one) added nothing and got the hash of the heading before it: its parent, here. Its `Parent` was then its own hash, and `After`'s walk up the outline (`plugs/mermaid` and its copy in `plugs/gantt`) never ended. go-org writes a marker for an empty title now (`TestUntitledHeadingHasItsOwnHash`; no other heading's hash changes), and both walks stop on a heading they have already seen.
2. **`POST /reformat` broke dynamic blocks and planning.** go-org read the colon of `#+BEGIN:` as a parameter and wrote `#+BEGIN : name` ... `#+END`, which Emacs does not see as a block; and `WriteHeadline` wrote the property drawer before the planning line, so after a reformat org no longer read SCHEDULED/DEADLINE at all. The dynamic block regexps take the colon as part of the keyword, the writer puts planning first and writes `=>  1:00` the way org pads it (`TestRewriteKeepsDynamicBlocksAndPlanning`). `Reformat` also handed a nil file to the writer for a name it did not hold. The writer's other fixture differences (`TestOrgWriter`) were there before and are unchanged.
3. **`/clockout` wrote the clock twice and above the DEADLINE.** It appended the clock to the parsed heading - `Drawer.Append` and `AddDrawer`, which prepends the drawer to the heading's children, ahead of its planning - and rewrote the whole file. It is a line edit now (`writeClockLine` in `clock.go`, through `logInto`): top of the existing drawer, or a new one after the planning line and property drawer, at the heading's own indentation (`TestClockLinePlacement`). The report said `/clockin`; clocking in only records the clock, the write happens at clock out.
4. **`/setexclusivemarker` panicked on a hash target and tagged the old holder's children.** The old holders came from `HasTags`, which matches inherited tags, and each was toggled - removing the tag from the holder, adding it to every child. Then the target was looked up again by its hash after those writes, missed, and `sec.Hash` panicked. Holders are now only headings with the tag on their own line, the tag is removed rather than toggled, the target is pinned as file+olp before any write, and every change is a line edit of the headline (`editLocalTags`, through `setHeadlineParts`).

## Reported server bugs, second round (2026-10-10)

1. **Capture dropped `Priority` and `Props`.** `InsertEntryUsingTemplate` wrote the headline and tags and never read either (`orgs mcp`'s capture tool sends a priority). `withPriority` puts the cookie after the todo keyword; `withProperties` writes a drawer after any planning the template wrote, or merges into the template's own drawer, the template's values winning (`TestCapturePriorityAndProperties`).
2. **Auto clock-out sent no event.** `clockin`/`clockout` were published by the REST handlers, so the autoclockout plugin - and the implicit clock-out a clock-in does - said nothing on `/events`. `OrgsClock.ClockIn`/`ClockOut` publish them now; the handlers do not.
3. **Day pages: no folder, and a week early on Sundays.** `CreateDayPage` wrote without making its folder (and ignored the error); `getDayPageAt` took weekday-minus-start without wrapping, so a day before the start day in Go's Sunday-first numbering went to the next week's page, and an empty start day matched every name as a prefix and became Saturday. `weekStartOn` (`TestWeekStartOn`).
4. **`/tablerandomget` returned the header and `|---|` rules.** It picked from every row (and `rand.Intn(0)` panicked on an empty table). `tableDataRows`: not the rules, not the header above the first rule when rows follow it, not a formula table's special rows (`TestTableDataRows`).
5. **Deleted files stayed in `/files`.** The watcher called `LoadFile` on the gone name, the open failed, and nothing was forgotten until a restart. `LoadFile` now calls `UnloadFile` for a file that no longer exists (sections, named tables, file list, version; FileParts caches drop it on their next pass), and a removed folder unloads every file under it.
6. **Errors answered `{}`.** 47 handlers in `rest.go` did `json.NewEncoder(w).Encode(err)`; an error value has no exported fields. They go through `answerErr`: a `ResultMsg` with the error's text, 400 for an unreadable request (bad json, bad base64), 500 otherwise. worg's `doGet`/`doPost` and the Go rest client read the body whatever the status.

## Found driving the vscode plugin's tests (2026-10-11)

1. **A request straight after a write saw the file as it was before.** Only
   `writeLines` read its file back into the database; refile, archive, copy
   (`refile.go`), clock in/out and every `WriteOutOrgFile` caller wrote the
   file and left the re-read to the watcher. An archive sent the moment a
   refile answered looked its heading up by line in the pre-refile parse and
   archived half of the wrong one. Fixed once rather than per writer:
   `freshAfterWrite` (rest.go) runs `OrgDb.ReloadChanged` after every POST,
   PUT and DELETE, before the response is flushed - it re-reads each loaded
   file whose mtime moved (recorded by `LoadFile`).
2. **A file deleted behind the server's back was still written into.** An
   archive into a `_archive` file that had just been removed went into the
   parse left in memory and was lost. `ReloadChanged` unloads files that are
   gone.
3. **`/clock`'s target is not a hash.** Clocking in writes the LOGBOOK, which
   changes the heading's hash, so the clock remembers it as `file+olp`
   (`Id` = `"H1::H2"`). A client resolving it with `/hash` finds nothing; the
   plugin resolves the outline path itself.
4. **`/table/calc` (new) and `subtree=` on `/file/{type}` (new).** Not bugs:
   an editor needs to evaluate a table it holds unsaved, and to export one
   subtree; both are done without touching any exporter or formula code - see
   tablecalc.go and subtreeexport.go.

## 2026-10-15: markers after 1 Nov drawn and edited a day early

A Monday-to-Friday marker (`<2026-11-02 Mon>--<2026-11-06 Fri>`) showed as Sunday to Thursday in the chart and in its editor, and saving snapped back to Sunday, while the file was right. The ones before 1 Nov were fine. It shows in America/Vancouver: tzdata 2026b keeps BC on UTC-7 after 1 Nov 2026, so Go wrote `2026-11-02T00:00:00-07:00`. Chrome's and Node's ICU (2025b) still fall back to -8 that day and read the instant as `Sun Nov 01 23:00`. Found by asking `/search` for the marker and comparing with `new Date(...)` in the page. Fixed by reading every server org date through `orgMoment` (wall-clock fields, offset ignored) in gantt, agenda, search, kanban and the org editor; regression test in `gantt.test.ts`.

## 2026-10-17: lasting map effects that would not go away

The user found putting out domes and pillars "inconsistent": a second click sometimes put one out, sometimes left part of it frozen on the map, sometimes did nothing they could see, and "Put out all" did not always clear everything. Two bugs, one look:

- `AuraLayer` (worg `components/MapFx.tsx`) cleared its canvas, when the last aura went, through the transform the last drawn aura had left set - a scale of a square's size - so `clearRect(0, 0, w, h)` wiped a small part and the rest of the last frame stayed, no longer animating. Fixed by clearing with the identity transform (`wipe`), also on unmount.
- The click that puts one out tested every aura's circle on the floor, in plan squares. A dome, a pillar, a flame is drawn standing up from its spot, so a click on what can be seen of it was outside that circle and put a second one down instead (which then looked like the first not going). Fixed by `auraAt` testing a standing aura against its drawn reach (`auraReach`) in the picture's pixels.

- A third cause of "my click did nothing": the DM screen's rail and header tooltips are long and opened over the map, and a click landing on an open tooltip went to it, not the map. They are `disableInteractive` now. The first fix also put `sx={{ pointerEvents: 'none' }}` on the `Tooltip`, which Joy applies to the child: every header and rail button went dead ("the players' screen button doesn't bring anything up"). Found with a check that `elementFromPoint` at each labelled button's middle is inside it.

Found by: counting lit pixels on both screens' canvases after placing, clicking on the body, and "Put out all" (scratchpad `auratest.mjs`), which a screenshot would not show reliably.

## Tokens gone from a hand-written map (2026-12-29)

- A token put on a DM screen map was gone after switching away and back (first noticed while a session was recording, which had nothing to do with it). The map was a module's: a hand-written org file with a `.dungeon.json` beside it and no `* Map` heading. `writeDungeonState` refused every save ("has no Map heading to keep the fog under"), so tokens, fog, pins and fights lived only in the screen. The refusal showed as a small amber line, and the save made when the screen goes away ignored its answer entirely.
- Fixed in both halves: the server adds `* Map` at the end of the file when there is none (`TestDungeonStateNoMapHeading`); worg's `useDungeonPlay` keeps a refused state in a module-level `unsaved` map by file, the next DM screen on that map takes it over the file's copy and sends it again, and `saveError` is a red line under the header until a save is kept.

Found by: reproducing on the demo dungeon (tokens survived there), then reading the live server's log for the user's map - two `/dnd/dungeon/state` requests, and a file unchanged since Dec 11.
