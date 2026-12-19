# b9s architecture

b9s is a Go program built on [Bubble Tea](https://github.com/charmbracelet/bubbletea). It reads Beads issues from a Dolt server, SQLite or JSONL, renders them as a tree with a Markdown detail pane, and makes every change by running the `bd` CLI. This document describes the packages, the data flow and the decisions that shape them. The [user guide](USER_GUIDE.md) describes what the program does from the outside.

## Contents

- [Overview](#overview)
- [Packages](#packages)
- [Startup](#startup)
- [Data sources](#data-sources)
- [Memory preview adapter](#memory-preview-adapter)
- [Live reload](#live-reload)
- [Control socket](#control-socket)
- [The UI model](#the-ui-model)
- [Query state](#query-state)
- [Writes go through bd](#writes-go-through-bd)
- [Projects and the catalog](#projects-and-the-catalog)
- [People and identities](#people-and-identities)
- [The web UI](#the-web-ui)
- [Configuration](#configuration)
- [Decision records](#decision-records)

## Overview

```text
                 ┌──────────────────────────────────────────────────────┐
                 │ cmd/b9s: flags, config, project choice, tea.Program  │
                 └───────────────┬──────────────────────┬───────────────┘
                                 │ issues                │ watcher events
   ┌────────────────────┐        ▼                       ▼
   │ internal/datasource│  ┌─────────────────────────────────────────┐
   │  DoltReader        │─▶│ pkg/ui.Model (Bubble Tea)               │
   │  SQLiteReader      │  │  tree · detail · board · graph · prompt │
   │  JSONL (pkg/loader)│  │  query state · marks · pickers · forms  │
   └────────┬───────────┘  └───────────────┬─────────────────────────┘
            │ poll hash / fsnotify         │ exec
            ▼                              ▼
   ┌────────────────────┐        ┌────────────────────┐
   │ Dolt server / disk │◀───────│ bd CLI (writes)     │
   └────────────────────┘        └────────────────────┘
```

Reads and writes take different paths on purpose. b9s reads the store directly for speed and live reload. It never writes to the store itself, so the rules that `bd` enforces on create, update, close and delete apply to every change made in b9s.

Every `bd` run goes through `internal/bdrun`, with a literal argv and no shell. It runs under a deadline: 60 seconds for one write from the TUI, plus 2 seconds per issue in a batch, and 2 minutes for each `b9s attach` subcommand. At the deadline b9s kills `bd` and its whole process group. The exit status of `bd` decides the result whenever `bd` exits by itself, so a write that completed is never reported as a timeout, even when a child of `bd` still holds its output open.

## Packages

| Package | Role |
|---------|------|
| `cmd/b9s` | Flag parsing, configuration loading, startup project choice, data source discovery and the Bubble Tea program |
| `pkg/ui` | The whole terminal UI: the root `Model`, the tree, detail pane, board, graph, command prompt, pickers, forms, tutorial and the `IssueWriter` that runs `bd` |
| `pkg/model` | Domain types: `Issue`, `Release`, `Dependency`, `Status`, `Priority` and their parsing |
| `internal/datasource` | Source discovery and readers for Dolt, SQLite and JSONL, plus the Dolt watcher, the project catalog and the open-failure reasons |
| `internal/bdrun` | Finding and running `bd`: the deadline, the process-group kill, and the timeout and cancel errors |
| `internal/attach` | Attaching and detaching files: upload to the blob store, then a reference comment through `bd` (ADR 0024). `GC` deletes blobs that no comment references once they are older than the grace period, and checks each one again just before it deletes it |
| `internal/attachref` | The versioned attachment reference line in a comment, and the fold of comments into an issue's attachment list |
| `internal/blobstore` | Content-addressed blob storage with local and S3 backends, and store selection from the `attachments` config |
| `internal/control` | The control socket: instance registration, the verb set, picking the instance in the caller's tmux window, and the `b9s ctl` client side |
| `pkg/loader` | JSONL parsing, `.beads` directory lookup including `BEADS_DIR` and git worktrees, and git-history loading |
| `pkg/watcher` | File watching with debouncing, and a polling fallback on filesystems where events are unreliable |
| `pkg/identity` | The alias registry that maps creator and assignee names to people, agents and pools |
| `pkg/config` | `~/.config/b9s/config.yaml`: sort defaults, poll interval, recent projects. `hotkeys.yaml`: user hotkeys |
| `pkg/updater` | Self-update from GitHub releases: checksum and Sigstore provenance verification (ADR 0028), then rollback support. It reads `/releases/latest`, which skips a release candidate: GoReleaser publishes a `-rc` tag as a GitHub prerelease and does not push it to the Homebrew tap |
| `pkg/debug`, `pkg/version` | Debug logging behind `B9S_DEBUG`, and the running build: version and commit from the release ldflags, or from Go build info for `go install` and local builds |
| `pkg/testutil` | Deterministic fixture generators and assertion helpers for tests |
| `pkg/web` | `b9s web`: the HTTP API, the server-sent event stream, pairing and sessions, the write endpoint, and the embedded browser bundle in `dist` |
| `web` | The browser app in TypeScript, built with esbuild into `pkg/web/dist`, and its Playwright tests |
| `tests/e2e` | End-to-end tests that run the built binary in a pseudo-terminal |

`model.BuildReleases` derives milestone snapshots and their blocking epics from an issue snapshot at a supplied time ([ADR 0026](adr/0026-model-releases-as-milestone-issues.md)). Closing the milestone yields `released`. Otherwise, every epic closed yields `ready_to_ship`, a past due date yields `overdue`, and the rest are `planned`. Empty scope is ready. A missing blocking target prevents readiness until its type and status are known. Shared epics stay in each release so callers can report conflicting assignments. `model.EpicReleases` picks the one open release a view shows for each epic: the earliest due date, then the lowest ID. It returns the other open releases as conflicts. An epic held only by released milestones has no entry, because ADR 0026 counts it as unscheduled. The board's epic rail and rows, the tree's epic rows and the detail pane of an epic show that pick. The tree derives the pick for every epic when it receives its issue map, from the milestones and the issues they block on, so drawing a row is a map lookup.

`pkg/ui` is large because Bubble Tea keeps one model per program. The files split it by concern: `model.go` holds the root `Update` and key routing, `tree.go` the tree, `board.go` the board, `board_lanes.go` the epic lanes and cards, `board_epics.go` the epic index and the facts each epic cell shows (ADR 0030), `graph.go` the graph, `query_state.go` the query, `commands.go` the prompt aliases, `edit_modal.go` the forms, `issue_writer.go` the `bd` calls, and `project_*.go` the project header, table and switch.

## Startup

```mermaid
sequenceDiagram
    participant CLI as cmd/b9s
    participant DS as datasource
    participant UI as ui.Model
    CLI->>CLI: parse flags, load config.yaml
    CLI->>DS: OpenProject(startup folder)
    alt cannot open
        DS-->>CLI: OpenFailure(reason)
        CLI->>DS: OpenProject(last good recent project)
        Note over CLI: with --no-fallback or no terminal, exit 1 instead
    end
    CLI->>DS: DiscoverSources, load issues
    CLI->>UI: NewModel(issues), watcher
    UI-->>UI: show the popup with the reason, if any
```

`chooseStartupProject` in `cmd/b9s/main.go` decides which project the UI starts in. The folder b9s runs in is tried first. When it cannot be opened, the most recent project that opened successfully is tried, and the failure is shown in a popup once the UI is up. A script gets an exit status instead, so it never acts on the wrong project. See [ADR 0012](adr/0012-open-a-project-before-replacing-the-visible-one.md).

## Data sources

`DiscoverSources` in `internal/datasource/source.go` looks in the `.beads` directory of the current folder, or the one named in `BEADS_DIR`, and returns every source it finds:

| Source | Found through | Reader |
|--------|---------------|--------|
| Dolt server | `metadata.json` with `"dolt_mode": "server"` | `DoltReader` over `go-sql-driver/mysql` |
| Proxied Dolt server | `metadata.json` with `"dolt_mode": "proxied-server"` | `DoltReader` through bd's loopback proxy, as `root` without a password (`proxied_server.go`) |
| Embedded Dolt | `metadata.json` with `"dolt_mode": "embedded"` | `bd export` through `bdrun.Output`, parsed by `pkg/loader` (`embedded.go`) |
| SQLite | `beads.db` | `SQLiteReader` |
| JSONL | `issues.jsonl`, also through a linked worktree's main checkout | `pkg/loader` |

A Dolt server always wins. If the connection fails, `cmd/b9s` falls back to SQLite and then JSONL and records the error for the `D` health popup.

`SQLiteReader` reads `defer_until` when the column exists. NULL and empty dates leave `Issue.DeferUntil` unset. A schema without the column keeps its other fields through the same read.

`loader.FindJSONLPath` picks the JSONL file. It takes a non-empty file under a canonical name (`beads.jsonl`, `issues.jsonl`, `beads.base.jsonl`) first. A file under another name counts only when its first record is one the loader accepts as an issue, because bd keeps other journals in `.beads` (prefix routes, interactions) and a Dolt project keeps no export at all. An empty file counts only under a canonical name. With no file left, there is no JSONL fallback, and a Dolt project whose server refuses the connection opens as server down instead of as an empty project.

Embedded Dolt ranks with a Dolt server. b9s never opens the store: it runs `bd export` with `BEADS_DIR` set and parses stdout only, because `bd` holds the store's lock for as long as a process has it open. When the export fails, `OpenProject` reports it (`OpenNoBD` when `bd` is missing) and does not fall back to an `issues.jsonl` beside the store. A reload does the same: `ReadLeanFromDir` returns the failure, so the TUI keeps the issues on screen and shows the error. `LoadIssues`, `LoadIssuesFromDir`, `LoadLeanIssuesFromDir` and `ReadLeanFromDir` in `internal/datasource/load.go` give a failed read to `readExportInstead`. It reads the JSONL export in its place for every source except an embedded store. See [ADR 0025](adr/0025-read-embedded-dolt-through-bd-export.md).

`DoltReader` connects with the user and database from `metadata.json` and the password from `BEADS_DOLT_PASSWORD`. `resolveDoltAddress` (`internal/datasource/dolt_address.go`) picks the host and port with bd's own precedence: environment, then the port file bd writes for a server it started, then the Dolt server's `listener.port`, then `dolt.port` in `config.yaml`, then `metadata.json`. A project whose `metadata.json` names no port is the common case, because bd starts its server on a free port and records it only in `.beads/dolt-server.port`. The password is sent only to a loopback address or an endpoint listed in `B9S_TRUSTED_DOLT_ENDPOINTS`, so a cloned repository cannot redirect it. See [ADR 0013](adr/0013-trust-dolt-endpoints-before-sending-environment-credentials.md).

`MultiDoltReader` in `dolt_multi.go` opens one `DoltReader` per database for the all-projects view (`0`). It is read-only.

`OpenProject` returns `OpenedProject.Releases` alongside `Issues` for every source.
The releases are derived with `model.BuildReleases` from the same loaded issues
and dependencies, without another query or export. A comments-only failure keeps
both slices and reports `CommentsErr`. A first-page Dolt open derives only the
releases present in that page, so `Partial` applies to both slices. The full open
includes closed milestones and their `released` state.

## Memory preview adapter

`b9s memories` reads an isolated graph preview workspace through its matching `bd` binary. `internal/datasource/graph_preview.go` checks `graph_mode` and `graph_ready`, and its `GraphPreviewClient` wraps the preview reads: `bd memories` for summaries and literal search, `bd list --format records-json --all` for the inventory, `bd show --version` for a body at a retained version, `bd links` for incident Links and `bd versions` for the retained versions. It rejects `hasMore`, since the current CLI has no continuation cursor, and reports bd's refusal code in its errors. It opens no Dolt store directly.

Regular b9s embeds `pkg/ui/memory_view.go`: `M` opens Memory wires and `\` expands details. Wires are the only terminal relationship layout. They open with all context shown, and `Shift+Tab` collapses unrelated runs ([ADR 0047](adr/0047-show-all-wire-context-by-default.md)). The browser reuses the main model's loaded graph, keeps selection when hidden, and scopes asynchronous replies to the current project generation. Status and literal search filters produce the visible graph without changing its source snapshot. `DetectMemory` decides availability before any read: the workspace must be a ready graph workspace with a supported schema, and a bounded probe of `bd versions`, `bd links` and `bd memories` help output, cached per bd binary by `internal/bdrun/capability.go`, must find the preview dialect. Unless both hold, `M`, the web Memory tab and `b9s memories` state the reason in one line. `B9S_MEMORY=off` turns the views off; a graph workspace still loads its Issues from the inventory ([ADR 0046](adr/0046-memory-lever-keeps-graph-workspace-issues.md)). There is no version or branch allowlist, and cached data cannot conceal CLI capability failures. See [ADR 0045](adr/0045-probe-bd-help-before-memory-reads.md). The standalone command also opens the browser for direct list/version access. It reads a Memory's body and Links only when selected, caching them per Memory and version. With `--print`, `--id` or a non-terminal, it prints instead. See [ADR 0044](adr/0044-keep-terminal-memory-wires-and-detect-capabilities.md). The web graph draws each Link kind as its UML connector, with reader-set line thickness ([ADR 0048](adr/0048-draw-memory-links-as-uml-connectors.md)). The terminal wires draw the same connectors in heavy box-drawing glyphs from one table in `pkg/ui/memory_graph_view.go`, one labelled run per Link, and `Enter` or a click opens the selected record in a detail panel beside the wires that `Esc` closes ([ADR 0050](adr/0050-label-heavy-terminal-wires-and-open-a-wires-detail-panel.md)).

`GraphPreviewClient.Graph` in `internal/datasource/memory_graph.go` takes every node and Memory-owned Link from the inventory, then runs `bd graph --view generic --direction both` for components containing Issues or unknown Types. Issue informational Links are unowned, so these traversals supply Links absent from the inventory. Complete owned records take precedence over traversal summaries. Titles and bodies remain literal. Only Issues have lifecycle status. `b9s memories` reads the graph on the first press of `2`. The main TUI loads the Issues of an embedded `graph_mode: link` source that `DetectMemory` finds ready from the inventory alone, since its CLI refuses `bd export`; the inventory owns every Issue and its `child-of` and blocking Links. A probe that `bd` does not answer in time decides nothing, so the load reports its timeout rather than try the export. The graph, with its traversals, is read only when the Memory view opens or an Issue detail is shown, and is then cached by `.beads` directory (`StoreMemoryGraph`). `Graph` reports each finished traversal through its progress callback, and `MemoryBrowser.graphCmd` streams the latest count to the view and the detail as a progress bar. A reload of the Issues re-reads a graph that was read, keeping the old one on screen meanwhile. The tree's MEMORY LINKS column and detail section read that same cache through `TreeModel.SetDecisionLookup`. See [ADR 0051](adr/0051-read-the-memory-graph-on-request-with-progress.md). See [ADR 0042](adr/0042-show-native-memory-relationships-with-focus-wires.md).

The web Store reads that graph on the first request for it. Its authenticated, read-only `/api/memory-graph` endpoint, or `/api/issue` for an Issue's Memory Links, starts one background read per project and answers `loading: true` with `done` and `total` until it finishes. The finished read raises the version and publishes `changed`, so the browser fetches the snapshot, the graph and the open detail again; a reload re-reads a graph that was read. Once read, the endpoint serves native nodes, bodies and typed Links, or `available: false` with the one-line `reason` from `DetectMemory`. A failed read is reported to one request, and the next one retries. `web/src/memory.ts` polls every 250 ms while the graph loads and draws a progress bar. `web/src/memory.ts` assigns stable card positions and supports Type filters, neighbourhood highlighting, pan and zoom. The terminal offers focus wires with collapsed unrelated context, endpoint paging and a scrollable detail strip.

The browser offers network, radial and column arrangements. A bounded deterministic relaxation and collision pass place network cards before rendering. Explicit layout changes recalculate positions and fit the viewport. Selection and Type filtering reuse those positions. Overview scale shows record IDs, and the neighbour-fit control frames the selected record's incident Links.

The [Memory transport investigation](memory-read-research.md) keeps the CLI
boundary after comparing SQL and BDP. [ADR 0041](adr/0041-retain-cli-memory-reads-after-transport-probes.md)
records the locking, validation and snapshot requirements for a replacement.
It adds no automatic Memory graph refresh.

## Live reload

The active source decides how changes are detected:

- **Dolt.** `DoltWatcher` polls `DOLT_HASHOF_DB()` at `refresh.poll_interval`, 500 ms by default. That hash covers the working set, not only `HEAD`, so a write from `bd` shows up without a Dolt commit. In the TUI every watcher follows one `datasource.Activity`: after two minutes without input, or while the terminal has lost focus, it polls at `refresh.idle_poll_interval` (5 s), and after fifteen minutes every 30 s. The first key after idle closes the activity's wake channel and every watcher polls at once. `b9s web` attaches no activity and polls at the fixed interval. See [ADR 0061](adr/0061-back-off-the-dolt-poll-while-the-user-is-idle.md).
- **Embedded Dolt.** The same `DoltWatcher` polls a fingerprint of the store instead: the content of each `manifest` and the size of the chunk journal. Every other file is left out, because `bd` rewrites `journal.idx` and writes temporary manifests while it only reads, and those would turn each reload into the trigger for the next.
- **JSONL.** `pkg/watcher` uses fsnotify with a debounce window, and switches to polling on NFS, SMB and similar filesystems where events do not arrive.
- **SQLite.** The file is watched like JSONL.

Every path ends in the same reload message to the UI model, which reloads the issues and keeps the cursor, the marks and the fold state. `Ctrl-R` and `F5` send that message by hand.

A Dolt reload never runs inside `Update`. The handler starts the read as a command and the snapshot already on screen stays usable; the footer shows `reloading…` until the reply arrives. One read runs at a time: a change that arrives meanwhile only marks the snapshot stale, and the reply starts one follow-up read however many commits landed. Each reply carries the project generation it was started under, so a reply for a project the user has since left is dropped. A read that takes longer than 60 seconds is reported as a timeout and the current snapshot stays.

The TUI reads a Dolt server lean (`LoadLeanFromSource`, `DoltReader.LoadLeanIssues` in `internal/datasource/dolt_lean.go`): every issue's short columns, labels and dependencies, plus the text and comments of issues that are not closed and of epics. The rest arrive with `Issue.Abridged` set, which means their description, design, notes, acceptance criteria and comments are unknown, not empty. `pkg/ui/issue_text.go` loads one issue's text off the event loop when the detail pane shows it, and every action that copies, exports, edits or reads attachments takes its issue from `Model.wholeIssue`, which starts that load and reports it in the status line instead of acting on missing text. Fetched text is kept by issue and `updated_at`, re-applied after each reload while the issue is unchanged, and dropped on a project switch. `b9s web`, `b9s attach` and SQLite, JSONL and embedded sources read whole. See [ADR 0060](adr/0060-load-a-lean-snapshot-and-text-on-demand.md). After the first read, a reload reads only the issues whose row, comments or dependencies changed since the previous read's server time (`DoltReader.ReadLean` in `internal/datasource/dolt_delta.go`), and `finishDoltReload` in `pkg/ui/async_reload.go` merges them into the snapshot with `MergeLean`. A full read runs again after a failed read, on Ctrl-R or F5, after 20 incremental reads and five minutes after the last full one, which picks up label changes and removed dependencies that leave no timestamp. See [ADR 0062](adr/0062-read-only-what-changed-since-the-last-reload.md). Reads stay on SQL rather than `bd serve`: its HTTP API has no comments read and no change filter on the issue list, so it is a later source for writes and the events journal only. See [ADR 0063](adr/0063-keep-sql-reads-and-treat-bd-serve-as-a-later-source.md). At startup and on a project switch the TUI opens with `OpenProjectFirstPage`, which reads only the issues that are not closed and the epics (`DoltReader.LoadFirstPage`) and sets `OpenedProject.Partial`. `Model.Init` then sends `firstPageShownMsg`, which starts a full read through the reload path, and the project counts wait for its reply. The queries of one lean read run at the same time on a pool of `leanReadQueries` connections, and `cmd/b9s` connects the Dolt watcher while the first page is read. See [ADR 0064](adr/0064-show-the-first-page-before-the-full-read.md).

## Control socket

Every TUI instance serves `internal/control` on a unix socket in a 0700 state directory and writes `<pid>.json` beside it with its tmux pane. `b9s ctl` lists the registrations, drops those whose process is gone, picks the one in the caller's tmux window and sends one JSON request. The server checks the verb against a closed set and hands the request to the program with `tea.Program.Send`, so it enters `Update` like any other message. A request with `if_known` candidates becomes `ShowKnownBranchMsg`, which never waits for a missing id, so guessed ids leave no trace.

`branch <id>` becomes `ShowBranchMsg`. The model selects the issue and sets the branch filter; when the id is not loaded it keeps the request and retries after every message until a five-second deadline message ends it. See [ADR 0023](adr/0023-steer-a-running-b9s-through-a-control-socket.md).

## The UI model

`ui.Model` is the Bubble Tea root. `Update` routes a key in this order:

1. Modal overlays: the tutorial, the help overlay, the edit form, the status picker, the confirmation, the project table and the command prompt each take every key while open.
2. The query field, while it is being edited. Every key goes into the query, so a query letter never triggers an action.
3. Global keys: project digits, `L` and `A` pickers, `b` and `g` for the board and the graph, `e`, `K`, `Delete`, `Ctrl-N`, `Ctrl-E`, `?`, `:` and `/`.
4. The focused pane: `handleTreeKeys`, `handleBoardKeys`, `handleGraphKeys` or the detail pane.

A key that a global handler consumes never reaches a pane. `b` opens the board and `Alt-b` bookmarks a tree row. Board `g` and `0` reach board navigation before global view and project shortcuts. Active label and project filters own their text input before global shortcuts run. Table-driven routing tests exercise the keys advertised by help through `Model.Update`.

The label picker records the focus of the pane that opened it and restores that focus on cancellation or acceptance. Applying a label from detail keeps the displayed issue, even if the filtered tree or board selects another row. Issue actions resolve the displayed issue while detail has focus. Tree marks apply only outside detail.

The tree is always present. The board and the graph are overlays that `Esc` closes, and the detail pane sits beside the tree when the terminal is at least 100 columns wide, and over it otherwise. Each view owns its cursor and scroll state, and nothing else.

The detail pane renders only while `View` draws it (`detailVisible` in `pkg/ui/model.go`). A selection or data change while it is hidden marks it stale, and the end of `Update` renders it once it shows, so moving through the tree never pays for an issue's comments. `MarkdownRenderer` caches Markdown output and finished comment blocks by width and text, with one Glamour renderer per width, until the theme changes. On issues with 200 comments a cursor move with the pane open takes about 4 ms (`BenchmarkDetailCursorMove`).

`pkg/ui/markdown.go` renders supported Mermaid fences before Glamour renders the surrounding Markdown. It uses a vendored Go renderer for TD, TB and LR flowcharts and sequence diagrams. Sequence diagrams show participant boxes at both ends of the lifelines, except for participants destroyed before the footer. The footer is a local patch in the vendored renderer, so reapplying it is necessary after `go mod vendor`. Unsupported syntax, parser failures and output wider than the detail pane stay as source code. The renderer checks display width after layout and runs again when the pane width changes. The issue copy path still uses the original Markdown. See [ADR 0030](adr/0030-render-mermaid-as-terminal-text-in-the-detail-view.md).

The tree pane draws its rows in one of two layouts. The tree keeps each match's ancestors on screen, dimmed, and sorts siblings within their parent. Under the Created and Updated sorts a parent ranks by the newest date in its subtree, so fresh work on a subtask lifts its epic ([ADR 0032](adr/0032-rank-tree-parents-by-newest-descendant-date.md)). The flat list shows only the matches, one row each, sorted across the whole project. `t` chooses the layout and `.beads/tree-state.json` keeps the choice per project. A `type:` predicate in the query forces the list, because the context rows the tree would add are the types the query leaves out. See [ADR 0027](adr/0027-show-a-flat-list-for-type-queries-and-on-t.md). `F1`-`F4` write that predicate for epics, features, tasks and bugs: each key replaces the query's type terms with its own, and pressing it again removes it ([ADR 0034](adr/0034-bind-issue-types-to-function-keys.md)). User hotkeys from `hotkeys.yaml` run `:` commands, and a type or `issues` command with query terms replaces the query ([ADR 0035](adr/0035-take-hotkeys-from-a-k9s-style-hotkeys-file.md)).

## Query state

The root model owns one query string and parses it into an immutable `IssueQuery` before any view derives its rows. The tree, the board and the graph therefore filter the same result set instead of implementing their own matching. See [ADR 0001](adr/0001-use-one-query-state-across-tui-views.md).

Plain words match issue IDs, titles and labels fuzzily and nothing else, so every hit is explained by data visible in its row. Predicates target `id`, `title`, `status`, `priority`, `type`, `label`, `assignee` and `project`. Values within one field combine with OR, fields and negations with AND, and priority is exact so `p1` never matches `p10`. An incomplete predicate adds no constraint. See [ADR 0002](adr/0002-use-global-fuzzy-matching-with-a-focused-search-field.md) and [ADR 0004](adr/0004-limit-plain-fuzzy-search-to-primary-fields.md).

`branch:<id>` matches one issue by its exact ID, and the tree adds that issue's subtree as context. `f`, `:branch` and `b9s ctl branch` write it, so a level such as `bd-x.1` never pulls in `bd-x.10` or a reparented `bd-x.1.N`. See [ADR 0056](adr/0056-limit-the-branch-filter-with-an-exact-branch-predicate.md).

`release:v0.9.0` matches a whole, whitespace-delimited word in a milestone title, ignoring case. `IssueQuery.WithIssues` uses `model.BuildReleases` to find the milestone's member epics and follows `parent-child` edges to include all descendants. The milestone itself is not a hit. `release:none` matches only epics that `model.EpicReleases` leaves out, which are the epics with no open release, so the query and the release badges agree on what is unscheduled. A closed milestone still matches by version but does not schedule its epics ([ADR 0026](adr/0026-model-releases-as-milestone-issues.md)).

The TUI and `/api/query` resolve release membership against the full in-memory snapshot before applying other filters. A hidden milestone or parent therefore cannot break the path to a matching task. The TUI resolves membership again when the query or snapshot changes. There is no round trip to the store on each keystroke.

## Writes go through bd

```mermaid
sequenceDiagram
    participant User
    participant UI as ui.Model
    participant W as IssueWriter
    participant bd
    participant Store as Dolt / JSONL
    User->>UI: K on marked issues
    UI->>UI: confirmation lists the targets
    User->>UI: confirm
    UI->>W: CloseIssues(ids)
    W->>bd: bd close id1 id2 …  (cwd = checkout)
    bd->>Store: write
    W-->>UI: BdResultMsg(ok | error)
    Store-->>UI: watcher: hash changed, reload
    Note over UI: the store is the source of truth,<br/>so the UI never patches its own copy
```

`IssueWriter` in `pkg/ui/issue_writer.go` finds `bd` on `PATH` at startup and runs it with `exec.Command` inside the project's checkout. Every write is one of `bd create`, `bd update`, `bd close`, `bd delete --force` or `bd defer`. Bulk actions send all marked IDs in one `bd` call.

A `Checkout` value can only be built by `NewCheckout` from a folder that has a `.beads` directory, so a project opened from its database alone cannot reach `bd`. The writer answers such a request with a read-only message rather than running anything. The all-projects view is read-only for the same reason.

Bulk actions act on the marked issues, or on the cursor row when nothing is marked. See [ADR 0011](adr/0011-bulk-actions-act-on-marks-else-cursor.md).

## Projects and the catalog

The header lists recent projects from `config.yaml`, not folders discovered by scanning. A new project takes key `1`, a known project keeps its key, and `lock_recent` freezes the list. A recent project whose database denies the startup user is left out of the header for the session, and its counts always come from the checkout's configured source. See [ADR 0008](adr/0008-list-recent-projects-instead-of-discovered-folders.md) and [ADR 0015](adr/0015-hide-recent-projects-the-startup-user-cannot-read.md).

`:forget <number>` removes an inactive recent project by its current visible
header number, without opening its server. `Config.ForgetRecent` respects
`lock_recent`. `SaveRecentTo` excludes the explicit target from both the
in-memory and on-disk lists before merging, so the disk copy cannot undo the
removal. Other windows' additions and unrelated YAML settings and comments
survive. The UI applies the shorter list only after the atomic save succeeds.
A refresh already in flight may finish, but later header counts use the
shorter list. A stale window can still restore its own copy on a later save.

`:project` opens the project table, which lists the databases on the startup project's Dolt server that the startup user can read. `catalog.go` classifies each database into a closed `Reachability` set from the MySQL error number, so a down tunnel is never reported as refused access or the reverse. Opening a database without a checkout reads it as the startup user, the only credential b9s holds. See [ADR 0007](adr/0007-read-shared-beads-through-one-select-only-catalog-account.md) and [ADR 0009](adr/0009-open-entity-views-from-a-colon-command-prompt.md), superseded in part by [ADR 0027](adr/0027-show-a-flat-list-for-type-queries-and-on-t.md).

A project switch is a small state machine in `project_switch.go`. While a project is `Opening`, the current one stays on screen and usable, and it is replaced only once the new one has loaded. A deadline of ten seconds bounds the wait, with the Dolt connect timeout of five seconds inside it. A failure keeps the old project and shows the `OpenReason`, a closed set that the CLI and the TUI share.

Tree expansion, bookmarks and layout persist in the active project's `.beads/tree-state.json`, independently of whether a JSONL export exists. Startup passes the resolved beads directory, including `BEADS_DIR` overrides. A successful switch selects the destination's directory and clears the previous project's bookmarks and layout before loading destination state. A database opened without a checkout has no persistence directory and cannot write the previous project's state file.

## People and identities

Each issue carries a fixed Creator (`created_by`, with the git email in `owner`) and a changing Assignee. The readers fill `CreatedBy` and `Owner` in `internal/datasource/creators.go`, and leave them empty on schemas without those columns.

The names in those fields are aliases. `pkg/identity` resolves them to identities from the `bd` config key `b9s.identities` and from `bd`'s own `claim.pools`, and compares names as `bd`'s claim path does. `pkg/ui/identities.go` loads the registry off the update loop when a Dolt project opens and on every reload, and drops a load that finishes after a project switch.

```
config table ──▶ LoadIdentityConfig ──▶ identity.Parse ──▶ Registry
                                                            │
     assignee picker, filters, suggestions ◀────────────────┤
     Ctrl-N actor (BEADS_ACTOR > BD_ACTOR > git > USER) ◀───┤
     health popup: SQL login, You:, conflicts ◀─────────────┘
```

The Dolt SQL login is a workspace credential shared by every agent, so it is shown but never used as a person. See [ADR 0014](adr/0014-map-actors-to-identities-in-b9s-config.md).

## The web UI

`b9s web` (`cmd/b9s/web.go`) serves one project to browsers. It reuses the TUI's readers, watcher, query parser and `IssueWriter`, so the browser sees the same data and makes the same `bd` calls.

Ordinary board issues render as borderless title rows with status, short ID and
urgent priority. Selection highlights and wraps the title without adding
metadata or parent breadcrumbs. Complete issue details carry that context.
Epic summaries retain their description, counts and metadata, and same-cell
ordering and indentation retain hierarchy ([ADR 0065](adr/0065-keep-web-board-issue-rows-title-focused.md)).

```text
  phone ──https──▶ tailscale serve ──▶ 127.0.0.1:7979  pkg/web.Server
                                          │
             GET /api/snapshot, /issue,   │  Store: one open project,
             /query, /health, /projects   │  version counter, watcher
             GET /api/events (SSE) ◀──────┤
             POST /api/write ─────────────┼──▶ ui.IssueWriter ──▶ bd
                                          ▼
                                   Dolt / SQLite / JSONL
```

- **Store** (`store.go`) holds the open project and a version number that goes up on each watcher event. The snapshot is lean: long text and comments come from `/api/issue` when the detail opens.
- **Issue details** retain the snapshot title, status and relations if `/api/issue` fails. The panel offers Retry and remembers the failure for that issue, project and snapshot version. A new version refreshes the open issue.
- **Issue editing** binds the draft to the full issue ID and the project key returned by `/api/issue`. The editor ignores late replies after navigation, cancellation or another edit request. A project switch keeps the draft visible and disables Save until its project is active again. Save sends the draft's project key, which the server checks under the same lock it uses to select the checkout for `bd update`.
- **Events** (`/api/events`) send `hello` with the current version on connect, then `changed`, `project` and `health`. Under `--dev-assets` they also send `assets` when the served files change, and the browser reloads (`make web-dev`). The browser fetches a new snapshot when the version moves, so a missed event costs one fetch, never a wrong list.
- **Live read failures** keep the last snapshot visible, show a reload error and the offline banner, and reconnect through the stream's backoff. Leaving the page cancels its live snapshot request, stream and deferred gesture refresh. A page restored from the back-forward cache reconnects and compares the server version with the visible snapshot.
- **Project switches** start a fresh snapshot after the picker opens a project or another tab receives its project event. Ordinary refreshes share the pending request. Only the current request can replace the header and issue list.
- **Queries** go to the server (`/api/query`), which runs the TUI's `ParseIssueQuery`, so the browser never has a second query language.
- **Writes** (`write.go`) accept a closed set of operations, check them, and call `IssueWriter`. A failed `bd` answers 422 with its output. A write needs the session cookie and the `X-B9s-CSRF` header.
- **Auth** (`auth.go`) derives the pairing token from a secret in the config folder, so a paired phone stays paired across restarts. See [ADR 0020](adr/0020-pair-every-browser-with-a-persistent-token.md).
- **Session recovery** (`web/src/api.ts`) refreshes `api/session` only when a POST returns the CSRF middleware's exact 403 error, then replays the same request once. This recovers an open tab when a header-auth pod starts with a different secret. Writes keep their idempotency key, and CSRF recovery shares one replay limit with the network retry. Unrelated errors, a failed refresh and a failed replay reach the caller. A rotated pairing secret still requires pairing again.
- **Hosted project discovery** (`--discover-dolt --projects-root`) refreshes readable databases from the startup server on project-list and project-open requests. `SHOW DATABASES` plus a bounded `issues` probe excludes non-Beads databases. New databases get local metadata for `bd` writes. Lost databases leave the sheet, while transient failures retain the last discovered list. Discovery uses the existing server and auth secret.
- **Types**: `web/src/api.gen.ts` is generated from `types.go` by `TestGeneratedTypesAreCurrent`, and fails that test when stale.
- **Bundle**: `pkg/web/dist` is committed and embedded with `go:embed`. `dist/source.sha256` hashes the inputs, and `TestEmbeddedBundleIsCurrent` fails when `web/` changed without `make web`. The GoReleaser before-hook runs that test and `TestGeneratedTypesAreCurrent`, so a release cannot ship a stale bundle and needs no Node.
- **Mermaid**: the browser loads the pinned Mermaid asset only when a detail contains a Mermaid fence. It renders SVG in strict mode, keeps escaped source on failure, and preserves the original text for copy and edit. The asset is embedded with the web bundle. See [ADR 0031](adr/0031-render-mermaid-in-the-web-detail-view.md).

The browser app (`web/src`) keeps one module per concern: `api.ts` the fetch and SSE client, `data.ts` the snapshot and derived fields, `state.ts` the view state and filters, `render.ts` the DOM, `actions.ts` writes, sheets and undo, `gestures.ts` the pointer handlers, `nav.ts` the browser history, and `main.ts` the boot and live updates. `nav.ts` derives the place (view, detail stack, graph path) from the view state after each render and pushes, replaces or steps back a history entry, so no action has to call the History API itself. A live change that arrives while a finger is on a row waits until the gesture ends. See [ADR 0019](adr/0019-serve-a-mobile-web-ui-from-b9s-web.md).

## Configuration

`pkg/config` reads `~/.config/b9s/config.yaml`. The sort field names in `config.go` must stay in step with `ui.SortField`, and a test in `pkg/ui` checks that. An unknown field or direction makes the file fail to load, and a file that fails to load is ignored as a whole and never overwritten. See [ADR 0010](adr/0010-take-tree-sort-from-user-config.md).

## Decision records

The decisions behind this document live in [docs/adr](adr/). Each record is immutable once active. A change of direction gets a new record that supersedes the old one.

- [ADR 0001: Use one query state across TUI views](adr/0001-use-one-query-state-across-tui-views.md)
- [ADR 0002: Use global fuzzy matching with a focused search field](adr/0002-use-global-fuzzy-matching-with-a-focused-search-field.md)
- [ADR 0003: Capture mouse wheel with a terminal selection override](adr/0003-capture-mouse-wheel-with-shift-selection.md)
- [ADR 0004: Limit plain fuzzy search to primary fields](adr/0004-limit-plain-fuzzy-search-to-primary-fields.md)
- [ADR 0005: Bridge mobile controls through a shared terminal session](adr/0005-bridge-mobile-controls-through-a-shared-terminal-session.md)
- [ADR 0006: Route mobile previews through tailnet paths](adr/0006-route-mobile-previews-through-tailnet-paths.md)
- [ADR 0007: Read shared Beads through one SELECT-only catalog account](adr/0007-read-shared-beads-through-one-select-only-catalog-account.md)
- [ADR 0008: List recent projects in the header instead of discovered folders](adr/0008-list-recent-projects-instead-of-discovered-folders.md)
- [ADR 0009: Open entity views from a ':' command prompt backed by a closed alias table](adr/0009-open-entity-views-from-a-colon-command-prompt.md)
- [ADR 0010: Take the tree sort from the user config, never from project state](adr/0010-take-tree-sort-from-user-config.md)
- [ADR 0011: Bulk actions act on the marked set, otherwise on the cursor row](adr/0011-bulk-actions-act-on-marks-else-cursor.md)
- [ADR 0012: Open a project before replacing the visible one, and fall back to the last that opened](adr/0012-open-a-project-before-replacing-the-visible-one.md)
- [ADR 0013: Trust Dolt endpoints before sending environment credentials](adr/0013-trust-dolt-endpoints-before-sending-environment-credentials.md)
- [ADR 0014: Map actors to identities through a b9s-owned alias list in bd config](adr/0014-map-actors-to-identities-in-b9s-config.md)
- [ADR 0015: Hide recent projects the startup user cannot read](adr/0015-hide-recent-projects-the-startup-user-cannot-read.md)
- [ADR 0016: Keep two board layouts until one is chosen](adr/0016-keep-two-board-layouts-until-one-is-chosen.md)
- [ADR 0017: Choose board layout A and show epics three ways behind v](adr/0017-choose-board-layout-a-and-show-epics-three-ways.md)
- [ADR 0018: Show epics as a rail or as rows, and hide the closed column](adr/0018-show-epics-as-a-rail-or-rows-and-hide-closed.md)
- [ADR 0019: Serve a mobile web UI from b9s web with an embedded SPA](adr/0019-serve-a-mobile-web-ui-from-b9s-web.md)
- [ADR 0020: Pair every b9s web browser with a token that persists until renewed](adr/0020-pair-every-browser-with-a-persistent-token.md)
- [ADR 0021: Let b9s web trust a login proxy's email header for one owner](adr/0021-trust-a-login-proxys-email-header.md)
- [ADR 0022: Make the phone board's epic rail an index, with sticky lane headers](adr/0022-make-the-phone-epic-rail-an-index.md)
- [ADR 0023: Steer a running b9s through a control socket](adr/0023-steer-a-running-b9s-through-a-control-socket.md)
- [ADR 0024: Attach files through reference comments, not a schema change](adr/0024-attach-files-through-reference-comments.md)
- [ADR 0025: Read embedded Dolt through bd export, never by opening the store](adr/0025-read-embedded-dolt-through-bd-export.md)
- [ADR 0026: Model a release as a milestone issue that depends on its epics](adr/0026-model-releases-as-milestone-issues.md)
- [ADR 0027: Show a flat list for type queries and on t](adr/0027-show-a-flat-list-for-type-queries-and-on-t.md)
- [ADR 0028: Verify release provenance in the updater](adr/0028-verify-release-provenance-in-the-updater.md)
- [ADR 0029: Serve a public, writable demo from b9s web --public](adr/0029-serve-a-public-demo-without-pairing.md)
- [ADR 0030: Compact the board: one-line cards and an epic cell that says what the epic is and where it stands](adr/0030-compact-board-with-one-line-cards-and-epic-context.md)
- [ADR 0030: Render supported Mermaid blocks as terminal text in the detail view](adr/0030-render-mermaid-as-terminal-text-in-the-detail-view.md)
- [ADR 0031: Render Mermaid in the web detail view](adr/0031-render-mermaid-in-the-web-detail-view.md)
- [ADR 0032: Rank tree parents by the newest date in their subtree](adr/0032-rank-tree-parents-by-newest-descendant-date.md)
- [ADR 0033: Add a type quick filter and user-defined keybindings in config.yaml](adr/0033-add-a-type-quick-filter-and-user-keybindings-in-config.md)
- [ADR 0034: Bind issue types to function keys F1-F4](adr/0034-bind-issue-types-to-function-keys.md)
- [ADR 0035: Take hotkeys from a k9s-style hotkeys.yaml](adr/0035-take-hotkeys-from-a-k9s-style-hotkeys-file.md)
- [ADR 0036: Read the Memory Beads preview through its CLI](adr/0036-read-memory-preview-through-bd-cli.md)
- [ADR 0037: Browse the Memory preview in an interactive, lazily loaded TUI](adr/0037-browse-memory-preview-in-a-lazy-tui.md)
- [ADR 0038: Show the decision graph from one graph read, with status from Memory frontmatter](adr/0038-show-the-decision-graph-from-one-graph-read.md)
- [ADR 0039: Draw the Memory constellation in the browser](adr/0039-draw-the-memory-constellation-in-the-browser.md)
- [ADR 0040: Traverse only components that can contain unowned Links](adr/0040-traverse-only-components-with-unowned-links.md)
- [ADR 0041: Retain CLI Memory reads after transport probes](adr/0041-retain-cli-memory-reads-after-transport-probes.md)
- [ADR 0042: Show native Memory relationships with focus wires and a stable web graph](adr/0042-show-native-memory-relationships-with-focus-wires.md)
- [ADR 0043: Integrate Memory network and wires in the main TUI](adr/0043-integrate-memory-network-and-wires-in-the-main-tui.md)
- [ADR 0044: Keep terminal Memory wires and detect capabilities](adr/0044-keep-terminal-memory-wires-and-detect-capabilities.md)
- [ADR 0045: Probe bd help output before Memory reads](adr/0045-probe-bd-help-before-memory-reads.md)
- [ADR 0046: The Memory lever hides views but keeps graph workspace Issues](adr/0046-memory-lever-keeps-graph-workspace-issues.md)
- [ADR 0047: Show all wire context by default and toggle it with Shift+Tab](adr/0047-show-all-wire-context-by-default.md)
- [ADR 0048: Draw Memory Links as UML connectors](adr/0048-draw-memory-links-as-uml-connectors.md)
- [ADR 0049: Draw terminal Memory wires as UML connectors](adr/0049-draw-terminal-memory-wires-as-uml-connectors.md)
- [ADR 0050: Label heavy terminal wires and open records in a wires detail panel](adr/0050-label-heavy-terminal-wires-and-open-a-wires-detail-panel.md)
- [ADR 0051: Read the Memory graph on request and show its progress](adr/0051-read-the-memory-graph-on-request-with-progress.md)
- [ADR 0052: Use the calm terminal direction for responsive native web](adr/0052-responsive-native-web-redesign.md)
- [ADR 0053: Step the web epic rail's lanes through Compact, Open and Full heights](adr/0053-step-epic-rail-lanes-through-three-heights.md)
- [ADR 0054: Scroll only the cursor's cell in the web epic rail](adr/0054-scroll-only-the-cursors-cell-in-the-web-epic-rail.md)
- [ADR 0055: Keep the README a front page and the user guide the one reference](adr/0055-keep-the-readme-a-front-page.md)
- [ADR 0056: Limit the branch filter with an exact branch: predicate](adr/0056-limit-the-branch-filter-with-an-exact-branch-predicate.md)
- [ADR 0057: Switch the search between filter and find with Ctrl-F, and put occur on &](adr/0057-find-with-ctrl-f-and-occur-on-ampersand.md)
- [ADR 0058: Serve b9s web in previews and reach the TUI by kubectl exec](adr/0058-serve-b9s-web-in-previews-and-reach-the-tui-by-kubectl-exec.md)
- [ADR 0059: Gate pull requests on a subset of the tests and run the full matrix nightly](adr/0059-gate-pull-requests-on-a-subset-and-run-the-matrix-nightly.md)
- [ADR 0060: Load a lean snapshot and an issue's text on demand](adr/0060-load-a-lean-snapshot-and-text-on-demand.md)
- [ADR 0061: Back off the Dolt poll while the user is idle](adr/0061-back-off-the-dolt-poll-while-the-user-is-idle.md)
- [ADR 0062: Read only what changed since the last reload](adr/0062-read-only-what-changed-since-the-last-reload.md)
- [ADR 0063: Keep SQL reads and treat bd serve as a later source](adr/0063-keep-sql-reads-and-treat-bd-serve-as-a-later-source.md)
- [ADR 0064: Show the first page before the full read](adr/0064-show-the-first-page-before-the-full-read.md)
- [ADR 0065: Keep web board issue rows title-focused](adr/0065-keep-web-board-issue-rows-title-focused.md)
- [ADR 0066: Open specification references with explicit snapshot import](adr/0066-open-specification-references-with-explicit-snapshot-import.md)
