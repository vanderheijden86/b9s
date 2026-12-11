# b9s user guide

b9s is a keyboard-driven terminal UI for [Beads](https://github.com/steveyegge/beads) issues, modelled on [k9s](https://k9scli.io/). This guide covers every view, key, query and setting. The [README](../README.md) is the front page: what b9s is, how to install it and the first five minutes. This guide is the reference.

## Contents

- [Starting b9s](#starting-b9s)
- [The screen](#the-screen)
- [Tree view](#tree-view)
- [Detail pane](#detail-pane)
- [Search](#search)
- [Marks and bulk actions](#marks-and-bulk-actions)
- [Editing issues](#editing-issues)
- [Attachments](#attachments)
- [Creators, assignees and identities](#creators-assignees-and-identities)
- [Board view](#board-view)
- [Dependency graph](#dependency-graph)
- [Memory Beads preview](#memory-beads-preview)
- [Command prompt](#command-prompt)
- [Projects](#projects)
- [Agent fleet and git log](#agent-fleet-and-git-log)
- [Data sources](#data-sources)
- [Configuration](#configuration)
- [Help and tutorial](#help-and-tutorial)
- [Phone and browser](#phone-and-browser)
- [Mouse and tmux](#mouse-and-tmux)
- [Command-line options](#command-line-options)
- [Updating b9s](#updating-b9s)

## Starting b9s

Run `b9s` in a folder that has a `.beads` directory, or point `BEADS_DIR` at one:

```bash
b9s
BEADS_DIR=/path/to/repo/.beads b9s
```

In a linked git worktree b9s finds the `.beads` directory of the main checkout by itself.

`--filter` starts with a [query](#search) applied and `--repo` keeps only the issues whose ID starts with a prefix:

```bash
b9s --filter 'status:open label:backend'
b9s --repo api
```

`Ctrl-C` quits. b9s keeps the expand and collapse state of the tree, and whether `t` switched it to the flat list, in `.beads/tree-state.json`, so the next start looks like the last one.

## The screen

```text
┌──────────────────────────────────────────────────────────────────────┐
│ #  NAME      O  P  R │ shortcuts             │  b9s logo             │  header
│ 1  b9s       12 3  4 │ <1-9> project         │                       │
├──────────────────────────────────────────────────────────────────────┤
│ b9s  ·  Dolt 127.0.0.1:3306/b9s                                      │  title bar
├──────────────────────────────┬───────────────────────────────────────┤
│ ▸ [g9h] Epic: Run experiment │ # [g9h.2] Move to the cluster         │
│   ▸ [g9h.2] Move to the c…   │                                       │
│     • [g9h.2.1] Close the f… │ Status: open   Priority: P1           │
│                              │ ...                                   │  tree | detail
├──────────────────────────────┴───────────────────────────────────────┤
│ 3 open · 1 marked      j/k move  Enter open  / search  : command  ? │  status line
└──────────────────────────────────────────────────────────────────────┘
```

- **Header.** The project table with the recent projects on `1`-`9`, the key hints and the logo. `Ctrl-E` or `H` hides and shows it.
- **Title bar.** The project name and its data source.
- **Tree and detail pane.** Side by side when the terminal is at least 100 columns wide, otherwise the detail pane opens over the tree. `<` and `>` move the divider.
- **Status line.** Counts, the active filters and marks, the key hints for the focused pane, and the result of the last action.

## Tree view

The tree is always present. Every issue sits under its parent, and an issue without a parent sits at the top level.

### Moving

| Keys | Action |
|------|--------|
| `j` `k`, `Up` `Down` | Move the cursor |
| `h` | Collapse the issue, or go to its parent when it is already collapsed |
| `l` | Expand the issue, or go to its first visible child when it is already expanded |
| `p` | Go to the parent |
| `{` `}` | Go to the first or last sibling |
| `PgDn`, `Ctrl-B` `PgUp` | Page down and up |
| `Ctrl-D` `Ctrl-U` | Half a page down and up |
| `Home`, `End` `G` | Go to the top, the bottom |

### Folding

| Keys | Action |
|------|--------|
| `Tab` | Fold or unfold the issue under the cursor |
| `Shift-Tab` | Fold or unfold the whole tree |
| `X`, `Z` | Expand all, collapse all |
| `Ctrl-A` | Switch between expand all and collapse all |

### Filtering

| Keys | Action |
|------|--------|
| `o`, `C`, `r`, `a` | Show open, closed, ready or all issues |
| `L`, `A` | Put the labels or the assignees on `1`-`9`; press a digit to filter, `a` to clear |
| `F1` `F2` `F3` `F4` | Show only epics, features, tasks or bugs. The key writes `type:<name>` into the search query in place of any other type term and keeps every other term; the same key again removes it. `Esc` clears the whole query. Works in the list, tree and board, and the header's type legend shows the keys. Help is on `?` only |
| `f` | Show only the top-level branch of the issue under the cursor. Each further press steps one parent down the path to that issue (epic, child epic, feature), skipping an issue without children, and the press after the lowest one shows the whole tree again |
| `x` | Show only the subtree of the issue under the cursor. Press again to undo |
| `F` | Follow: when another agent changes an issue, move the cursor to it |
| `Alt-B`, `B` | Bookmark the selected issue, or cycle through bookmarks. `b` opens the board |

Ready means open with no open blocker. Filters compose with each other and with the [search query](#search).

### Sorting and columns

| Keys | Action |
|------|--------|
| `s` | Pick the sort field and direction for this session |
| `\|` | Choose for each optional column whether it is automatic, shown or hidden: Dispatch, Updated, ID, Priority, Creator, Assignee, Created, Deferred and Due. Dispatch, Priority, ID and Created show by default. Dispatch reads the harness-neutral `dispatch:<STAGE>` label. Choices are saved in `ui.columns` in your b9s config. |
| `T` | Switch every time column between an age (`2h ago`, `in 3d`) and the local date and minute (`30-09 14:05`, or `09-30 14:05` in a month-first locale) |
| `Ctrl-W` | Toggle wide columns |

The four time columns each show one field, whatever the sort: Created (`created_at`), Updated (`updated_at`), Deferred (`defer_until`, set by `bd defer --until`) and Due (`due_at`). Only Created shows by default, as an age. An issue without a defer or due date leaves that cell blank. The current sort shows beside the Issue header, for example `Issue [Created ▼]`.

Column choices survive restart and apply across projects. For example, `ui.columns.dispatch: hide` hides Dispatch. Values are `auto`, `show`, and `hide`. Column keys are `dispatch`, `updated`, `id`, `priority`, `creator`, `assignee`, `created`, `deferred`, `due`, and `memory_links`. The picker preserves other settings and reports save errors in the footer. `Ctrl-W` changes the current view only.

Dates put the day first (`30-09`) unless the locale is month-first, as in the United States, Canada and the Philippines. On macOS b9s takes the region from System Settings (`AppleLocale`), because terminals often export `LC_ALL=en_US.UTF-8` whatever the region. Elsewhere it reads `LC_ALL`, `LC_TIME` and then `LANG`. Set `ui.date_order` to `dmy` or `mdy` to choose the order yourself.

Under Created and Updated a parent ranks by its newest descendant, so an epic moves up when a subtask is added or changed ([ADR 0032](adr/0032-rank-tree-parents-by-newest-descendant-date.md)).

The sort fields are priority, created, updated, title, status, type, deps and deferred. Deferred puts the issue that comes back soonest first, and issues without a defer date last in either direction. The default comes from the [configuration file](#configuration), and the tree starts sorted by creation date, newest first.

### Other tree keys

| Keys | Action |
|------|--------|
| `Enter` | Move focus to the detail pane |
| `d` | Show or hide the detail pane |
| `\` or `:layout` | Stack the detail pane below the tree at full width, or put it back to the right |
| `<`, `>` | Shrink or grow the tree's share of the screen |
| `c` | Copy the issue ID and title to the clipboard |
| `Ctrl-N` | Create an issue |
| `e`, `S`, `K`, `Delete` | Edit, set the status, close, delete ([bulk actions](#marks-and-bulk-actions)) |
| `t` | Show a flat list instead of the tree, and back. The sort then runs over every issue, so `s` → Updated puts the latest changes at the top. b9s remembers the choice per project ([ADR 0027](adr/0027-show-a-flat-list-for-type-queries-and-on-t.md)) |
| `v`, `:wrap` | Wrap long titles onto extra lines, or truncate them to one line again |
| `R`, `I` | List the issue's [attachments](#attachments) and open one, attach files |
| `:update` | Open the update confirmation when a newer b9s release is available |

`Esc` closes a tree popup first, then leaves occur or XRay, then clears the
query and remaining filters. With no active mode or filter, it asks to quit.
The flat layout stays on `t` (ADR 0027). Backtick opens the tutorial.

## Detail pane

`Enter` moves focus to the detail pane, and `Enter` or `Esc` moves it back. The focused pane has the bright border, and the footer shows its keys. The header shows the full issue ID, including the project prefix.

The pane opens with a card framed in the issue's status colour: type, ID and last update (its age, with the exact local time below it), the title, then status, priority, creator and assignee. Below the card come the created date, owner, scheduling dates and labels, then the description, design, acceptance and notes as Markdown. Due and deferred-until dates include the local time in both terminal and web details, and in copied terminal Markdown. Unset scheduling dates are omitted. An issue with children lists them with a done count and a progress bar. A relations list shows the parent, blockers and the issues it blocks, then the [attachments](#attachments), and the comments come last.

Status and priority badges keep their background colours in light and dark
terminals. Badge text keeps its theme colour when its contrast against the fill
is at least 4.5:1, otherwise it uses black or white, whichever has more contrast.
This includes the status chip in the detail card and accounts for the terminal's
colour depth. Monochrome terminals use their default text and background.
Custom ANSI palettes can change the colours a terminal actually displays.

Mermaid code fences render as terminal diagrams for `graph` and `flowchart` with TD, TB or LR direction, and for `sequenceDiagram` ([ADR 0030](adr/0030-render-mermaid-as-terminal-text-in-the-detail-view.md)). Other types, diagrams that fail to render, and diagrams wider than the pane stay as code. Widen the pane to retry a wide diagram. Copying an issue keeps the Mermaid source.

| Keys | Action |
|------|--------|
| `j` `k` | Scroll |
| `Home`, `End` | Jump to the top, the bottom |
| `n`, `p` | Open the next or previous sibling in tree detail, including children beyond the ninth |
| `1`-`9` | Open the child with that number in the CHILDREN list. In the detail pane the digits stand for children, not projects |
| `Backspace` | Go back to the issue a child's number was pressed on |
| `Ctrl-O` | Choose another issue by ID or title and preview it in a read-only modal |
| `c` | Copy the whole issue as Markdown |
| `d` | Hide the pane |
| `Enter`, `Esc` | Return to the tree |

To reach any visible child from its parent's tree detail, press `1`-`9` to open
a visible numbered child, then use `n` and `p` to move through its visible
siblings. These keys skip hidden siblings without changing the filter.
There is no nine-child limit. Siblings follow the tree's order, which can
differ from the CHILDREN list's numbering.
`Backspace` returns to the parent even after moving through siblings.

If all nine numbered children are hidden by the filter, press `Enter` to return
to the tree. If the parent is folded, press `l` to expand it.
On the expanded parent, press `l` to select its first visible child, then
`Enter` to open that child's detail. Use `n` and `p` to reach the other visible
children. Child numbers and the active filter stay unchanged.

From a board or graph detail, press `Esc` until the tree has focus, then `Enter`
to open its detail before using this path.

`Ctrl-O` on a list or tree row (including the flat list), or on a board card,
previews the selected issue directly. In the detail pane, it opens a chooser
with related and mentioned issues first. Type an ID or title to search all
loaded issues, including those hidden by the current filter. Use `Up` and
`Down` to select, then `Enter` to preview.

The preview accepts only scrolling (`j`/`k`, arrows, page keys, `Home`/`End`),
`n`/`p` to cycle a child issue's siblings, `Esc` to close, and `Ctrl-C` to quit.
Sibling cycling wraps and includes loaded siblings hidden by the original
filter. It has no issue actions. `Esc` returns directly to the original
detail or row with its selection, query, scroll position and child history.
`Ctrl-O` does not replace an existing default binding.

## Search

Press `/` to query the loaded issues. The query field appears only while you type. Results update with every keystroke. Query letters never trigger actions.

| Keys | Action |
|------|--------|
| `Enter` | Hide the field and keep the query |
| `/` | Edit the query again |
| `Left`, `Right` while editing | Move the caret through the query. Typed or pasted text inserts at the caret, and `Backspace` deletes the character before it |
| `Up`, `Down` with a typed query | Hide the field, keep the query and move to the previous or next result |
| `Up`, `Down` with an empty query or while browsing history | Recall the previous or next submitted query. Down past the newest restores your draft |
| `Alt-Up`, `Alt-Down` while editing | Recall history even with a typed draft |
| `Esc` | Clear the query |
| `Tab` | Complete a field name, a value, a label or a word from the loaded issues |
| `n`, `N` | Go to the next or previous match |
| `Ctrl-F` | With no query, open the query field in find mode. With a query, switch it between filter and find. Find hides nothing: the hits are underlined in orange and the field reads `find /` |
| `&` | Occur: show only the matches. Press again to show the tree |

`/` filters, as it does in a k9s table: issues without a hit leave the view. `Ctrl-F` makes the same query find, as `/` does in a k9s YAML view: every issue stays, `n` and `N` step through the hits and unfold the branch around each one. With no query, `Ctrl-F` opens the field in find mode, so you can type straight away. The mode lasts until you press `Ctrl-F` again, also through `Esc` and new queries. Status and type keys write into the query, so in find mode they mark issues instead of hiding the rest. `&` is the occur key from `less`. See [ADR 0057](adr/0057-find-with-ctrl-f-and-occur-on-ampersand.md).

Result navigation takes precedence over history for a nonblank typed query. A blank or whitespace-only query keeps the field open for history recall. After recall starts, plain `Up` and `Down` continue through history, even though a recalled query contains text. `Enter` keeps a recalled query and returns to the results. `Alt-Up` and `Alt-Down` provide history recall from any draft. After you return to the results, plain arrows continue moving through results and `/` edits the query again.

History keeps the latest 100 nonempty queries accepted with `Enter` or a result-navigation arrow, without consecutive repeats.
Each checkout saves its history in `.beads/search-history.json` for later sessions.
Without a checkout, history lasts for the current session. `Esc` discards a query without adding it to history.

### Plain words

Plain words match issue IDs, titles and labels, and every word must match. Short words match as a subsequence, so `inh map` finds `[inh] Inheritance mapping`. Longer words need contiguous text. Descriptions, notes, comments and dependency text are never searched, so every result is explained by what you see in the row.

### Predicates

A predicate narrows one field:

| Predicate | Example |
|-----------|---------|
| `id:` | `id:7rt1` |
| `title:` | `title:search` |
| `status:` | `status:open` |
| `priority:` | `priority:1` or `priority:p1` |
| `type:` | `type:epic` |
| `label:` | `label:ui` |
| `assignee:` | `assignee:andre` |
| `project:` | `project:b9s` |
| `branch:` | `branch:bd-7rt1.2` |

Different fields combine with AND. Repeated values for one field combine with OR. `!` excludes a match. Priority is exact, so `p1` does not match `p10`. `branch:` is exact too: it names one issue by its full ID, and the tree shows that issue with its subtree and its parents. `f` and `:branch` write it, because a fuzzy `bd-x.1` would also show `bd-x.10` and every `bd-x.1.N` ([ADR 0056](adr/0056-limit-the-branch-filter-with-an-exact-branch-predicate.md)). An incomplete predicate such as `label:` adds no constraint, so the list stays visible until you type a value.

```text
status:open status:blocked type:epic     open or blocked epics
priority:p1 label:frontend !assignee:me  someone else's P1 frontend work
```

### What the tree shows

A hit keeps its whole branch: the parents up to the top-level issue, and everything below it. Branches without a hit are hidden, so matching an epic shows its features and tasks, and a matching standalone task shows on its own. Hit rows keep their colours and the rest of the branch is dimmed. `Tab` still folds a revealed branch. The board keeps the same descendants, so a child shows under its matched epic even when its own ID does not contain the epic's.

```text
query "tunnel"                              query "acceptance"
▸ [3bg] Epic: UAT             (dimmed)      ▸ [3bg] Epic: User Acceptance   (hit)
└─ ▸ [3bg.1] Verify           (dimmed)      ├─ ▸ [3bg.1] Verify            (dimmed)
   └─ • [3bg.1.1] … tunnel    (hit)         │  └─ • [3bg.1.1] Connect     (dimmed)
                                            └─ ▸ [3bg.2] Deploy Acceptance (hit)
```

The first match is placed in the upper third of the viewport, not at the bottom edge. Matches are counted within the active status, label and assignee filters, and within the subtree when `x` is active.

## Marks and bulk actions

| Keys | Action |
|------|--------|
| `Space` | Mark or unmark the issue under the cursor |
| `m` | Mark the issue under the cursor and move to the next row |
| `V`, `Ctrl-Space` | Mark the range from the nearest mark to the cursor |
| `u` | Unmark the issue under the cursor and move to the next row |
| `Backspace` | Move to the row above and unmark it |
| `Ctrl-\`, `U` | Clear all marks |
| `M` | Open Memories for the current graph workspace |

`K` (close), `Delete` and `S` (set status) act on every marked issue, or on the cursor row when nothing is marked. Close and delete ask for confirmation first, and the confirmation lists the issues it covers. When the issue under the cursor disappears, the next issue takes its row.

In the close confirmation, press `Enter` or `Y` to close, or `Esc` to cancel.

`m`, `u`, `Backspace` and `U` keep their Emacs dired meanings, so pressing `m` several times marks consecutive issues.

`V` and `Ctrl-Space` do the same thing. macOS claims `Ctrl-Space` for input-source switching by default, so `V` is the key that always works.

## Editing issues

Every change goes through the `bd` CLI, so b9s and `bd` always agree on what is stored. b9s needs `bd` on `PATH` and a local checkout of the project to run it in. A project opened from its database alone is read-only, and the status line says so when you try to write.

| Keys | Action | Runs |
|------|--------|------|
| `e` | Edit the issue in a form | `bd update` |
| `Ctrl-N` | Create an issue | `bd create` |
| `S` | Pick a status: open, in_progress, blocked, deferred, pinned, hooked, review or closed | `bd update --status` |
| `K` | Close, after confirmation. For one issue, `C` in the dialog (Comment and close) asks for a comment, adds it, then closes | `bd close`, `bd comments add` |
| `Delete` | Delete, after confirmation | `bd delete --force` |

The edit form has the fields Title, Status, Description, Priority, Type, Assignee, Labels, Defer until and Notes, and shows the Creator in its title. `Tab` and `Shift-Tab` move between fields, and `Enter` starts a new line in Description and Notes. `→` at the end of the typed text completes an assignee or label. `Ctrl-E` opens Description or Notes in `$EDITOR` and reads the text back when the editor exits. `Esc` cancels. `Ctrl-S` saves from any field, and `Enter` saves from every field except Description and Notes. The line under the form title names these keys.

Defer until shows the existing timestamp. Entering or changing a date, such as `tomorrow` or `+3d`, runs `bd defer --until` and sets the status to deferred, even if another status is selected. Clearing an existing date clears the schedule and returns a deferred issue to open, unless you select another status. Leaving the date unchanged preserves the schedule. Selecting deferred with no date defers an issue indefinitely.

The view reloads by itself once `bd` has written, because b9s watches the data source. The all-projects view (`0`) is read-only.

The label picker returns to the pane that opened it, on `Esc` or `Enter`.
In the detail pane, applying a label keeps the displayed issue, even when that label excludes it from the tree or board.
`e`, `K` and `Delete` target the displayed issue.
Tree marks apply when the tree has focus.

## Attachments

Files attach to an issue through a reference comment, and the bytes go to a blob store that b9s configures and Beads never sees ([ADR 0024](adr/0024-attach-files-through-reference-comments.md)). Attachments are off until the [configuration file](#configuration) has an `attachments` section.

| Keys | Action |
|------|--------|
| `R` | List the cursor issue's attachments in a picker: `j`/`k` to move, `Enter` to open the highlighted one, `Esc` to cancel |
| `I` | Attach files to the cursor issue. Type one path per line, or several on one line separated by spaces (quote a path that contains a space, e.g. `"my file.txt"`). `Ctrl-S` submits and `Esc` cancels |

The detail pane shows an issue's attachments above its comments. Opening one downloads the file into a private per-run temporary directory, under the name it was attached with, and hands it to the system opener (`open` on macOS, `xdg-open` on Linux). b9s trusts the downloaded bytes, not the attachment's declared type: opening needs the sniffed content and the file name's extension to agree on one of image (except SVG), PDF, plain text, audio or video, so a disguised extension (a `.sh` or `.desktop` file whose bytes happen to sniff as text) never reaches the opener on the strength of the sniff alone. Anything else downloads without opening, and b9s shows the download path in the footer. In `b9s web`, where a session has no local file system to open into, `Enter` prints an OSC 8 hyperlink to a presigned URL, which needs the `s3` backend. A project with no `attachments` section still shows the list; `Enter` names the setting to add.

In the `I` form, a leading `~` expands to the home directory, and a relative path resolves against the project's directory (the same checkout `bd` runs in), not wherever the `b9s` process was launched from. One submission attaches at most 50 files. The footer shows progress while the upload runs, then a summary of how many files attached, were already stored, or failed, with the first error's text. A successful attach reloads the issue so the detail pane picks up the new attachment.

`R` and `I` are not available in all-projects mode (`0`): the merged issue list does not track which project's blob store each attachment belongs to. `I` also refuses when the project has no local checkout to write through.

### The attach command

`b9s attach` attaches and retrieves files without opening the TUI:

```
b9s attach <issue-id> <file>...          upload one or more files, then write the reference comment
b9s attach --detach <issue-id> <sha256>  write a comment that marks a hash detached
b9s attach list <issue-id> [--json]      list an issue's current attachments
b9s attach get <issue-id> <sha256|name> [-o path] [--force]   download one, by full hash, a hash prefix, or its name
b9s attach url <issue-id> <sha256|name>  print a presigned URL (s3 backend only)
b9s attach gc [--apply] [--grace 24h] [--json] [--allow-empty-references]   reclaim blobs no live comment references
```

`get` refuses to overwrite an existing file (or a symlink) at its output path; pass `--force` to replace it. On a project whose data source is a plain `issues.jsonl` file, `attach list` can lag behind an `attach` made moments earlier, until `bd` writes its next export.

`gc` lists every blob under the project's prefix, reads every comment in the database, and reports the blobs no live attach comment (`attachref.Collect`, detach-aware) still references and that are older than `--grace` (default: the config's `gc_grace`, 24h). It is a dry run unless `--apply` is given; with `--apply`, each candidate is re-checked immediately before deletion, so a blob re-attached after `gc` first listed it survives even under load. A key `gc` cannot parse back into a project blob is reported as unrecognised and never deleted. If the referenced set comes back empty while blobs exist, `gc` warns, and `--apply` additionally refuses to run unless `--allow-empty-references` is given, since an empty referenced set is far more likely a wrong database or a failed comments load than a project with zero live attachments.

### Attachment settings

The `attachments` section of the [configuration file](#configuration) chooses the blob store:

```yaml
attachments:
  backend: s3           # s3 or local
  max_bytes: 26214400   # 25 MiB
  gc_grace: 24h
  local_dir: ""         # local backend only; default <beads dir>/attachments
  prefix: acme          # the workspace; default is the project's database name; applies to both backends
  local_with_dolt_server: false # required true to use the local backend when the project is a Dolt server
  s3:
    endpoint: https://s3.example.com
    region: eu-central-1
    bucket: acme-beads-attachments
    path_style: false
    url_ttl: 15m         # at most 168h (7 days): the S3 presign limit
    credential_command: "" # prints two lines: access key id, secret
```

The section never holds credentials: the `s3` backend reads them from `B9S_ATTACHMENTS_S3_ACCESS_KEY_ID` and `B9S_ATTACHMENTS_S3_SECRET_ACCESS_KEY`, or from `s3.credential_command`, which must print exactly two lines (access key id, then secret) within 10 seconds. Only the fields shown above are accepted under `attachments` and `attachments.s3`; any other key, and any YAML alias or merge (`<<`) node anywhere in the section, makes the whole file fail to load, naming the key it rejected.

The `local` backend is refused for a project whose data source is a Dolt server unless `local_with_dolt_server: true` is set. A shared Dolt server reached through an SSH tunnel looks like loopback from every machine, so a host-based check cannot tell it apart from Dolt running solo, and files the local backend writes are invisible to every other operator sharing that server.

## Creators, assignees and identities

Every issue carries two people, and b9s shows them as separate fields:

| Field | Source | Changes |
|-------|--------|---------|
| Creator | `created_by`, the `bd` actor at creation time, with `owner` (the creator's git email) as detail | Never |
| Assignee | `assignee`, whoever holds the issue now | On every reassignment |

The detail pane and the board detail show both. In the tree, `|` adds either one as a column.

The terminal and web issue details also show **Close Reason** and **Metadata**
when those fields contain data. Metadata appears as formatted JSON, including
branch names, worktree paths and nested values. Empty metadata objects are hidden.
Copying an issue as Markdown includes both sections. In the terminal detail pane,
press `c` to copy the whole issue.

`Ctrl-N` fills in the Assignee with you, and the form title reads `as @you`. b9s finds you as `bd` does: `BEADS_ACTOR`, then `BD_ACTOR`, then `git config user.name` in the project, then `USER`. It passes that name to `bd create --actor`, so it becomes the Creator. Changing the Assignee field changes only the assignee.

### Mapping names to people

The same person often appears under several names: a git user name, an email, a lane agent name. List them once in the `bd` config key `b9s.identities`, and b9s shows one name for all of them:

```bash
bd config set b9s.identities '[
  {"name": "alice", "kind": "human", "aliases": ["alice@example.invalid", "asmith"]},
  {"name": "lane-agents", "kind": "agent", "aliases": ["ubuntu", "BrownBear"]}
]'
```

- `kind` is `human`, `agent` or `pool`. Every name in `bd`'s own `claim.pools` key is a `pool` without further configuration.
- Names match as `bd`'s claim path compares them: `.`, `_` and `-` count as one separator, so `gastown.mayor` and `gastown_mayor` are the same name.
- A name without an entry shows as itself.
- The detail pane, board detail and tree Creator/Assignee columns show the identity name with the stored alias beside it when they differ, for example `@alice (@asmith)`. Identical names appear once. Tree person columns normally use at least 12 cells and grow to fit, up to a quarter of the terminal width each. They shrink to fit the space left by the other columns, the row prefix and the title, while keeping their headings visible. Longer labels are truncated.
- The assignee picker (`A`) and the edit form's suggestions list each identity once, with the counts of all its aliases. Humans come first, then agents and pools, tagged `(agent)` and `(pool)`. Filtering on a name shows issues assigned to any of its aliases.
- An alias listed under two names is a configuration error. The first entry wins, and the health popup (`D`) reports the conflict.
- The list lives in the project database, so every clone and lane sees the same one, and it reloads with the issues. JSONL projects have no config table and show raw names.

The Dolt SQL login, for example `bd_b9s`, is one credential shared by every agent in a workspace. The health popup shows it as `SQL login: bd_b9s (shared credential)`, but b9s never treats it as a person. The popup's `You:` line shows who b9s creates issues as. See [ADR 0014](adr/0014-map-actors-to-identities-in-b9s-config.md).

## Board view

`b` opens the board and `Esc` returns to the tree. The board groups the visible issues into columns. `s` cycles the grouping:

| Grouping | Columns |
|----------|---------|
| Status | Open, In Progress, Blocked, Closed |
| Priority | P0 Critical, P1 High, P2 Medium, P3+ Other |
| Type | Bug, Feature, Task, Epic |

Columns with issues share the width equally. Each issue is one line: the type icon, the ID and the title, with `blocked X`, `lane: stage`, `blocks N` and `P0` or `P1` tags at the right end when they apply. Tags drop from the right before the title gets too short. Inside a lane the cards are in tree order: a card sits directly below its parent and is indented two cells per level, so a feature and its tasks read as a group. Only a parent in the same column and lane counts, so a task whose feature is in another column starts at the left edge. The epic of the lane is the lane's header and adds no level. Cards without a parent in the cell keep their order by priority and then newest first, and so do the children of one parent. A column narrower than 24 cells drops the indent. The selected issue expands to a boxed card: the title on up to two lines, the tag line, and a footer with the type icon, the ID, the priority and the age ([ADR 0030](adr/0030-compact-board-with-one-line-cards-and-epic-context.md)). Empty columns fold into narrow rails; `h` or `l` onto a rail opens it. The closed column is hidden until `c` shows it, and the bar above the board counts the hidden closed issues.

An issue belongs to its nearest epic ancestor through parent-child links. The board puts the issues of each epic in one horizontal lane, aligned across the columns, and has two designs for the epic itself ([ADR 0018](adr/0018-show-epics-as-a-rail-or-rows-and-hide-closed.md), [ADR 0030](adr/0030-compact-board-with-one-line-cards-and-epic-context.md)). `v` switches between them and keeps the selection, and `ui.board_epics` in the config sets the one used at start.

| Design | What it shows |
|--------|---------------|
| Epic rail (default) | A column on the left holds each lane's epic as a box as tall as the lane: its ID and title, the first sentence of its description, a completion bar with done/total and the open P0 and P1 count, the in-progress, waiting and ready counts, and its labels, owner, due date and last change. A due date in the past shows in red. A folded epic shows only its title and bar. The epic stays in view while its lane scrolls. A selected epic gets the same highlighted border and fill as a selected card. |
| Epic rows | A full-width box above each lane. Its first line holds the epic's ID and title, its counts, labels, owner and last change, and the completion bar with done/total on the right. Its second line holds the first sentence of the description. A selected epic gets the highlighted border and fill of a selected card. |

The web board uses borderless issue rows with status, short ID, title and only
P0 or P1. Selection highlights the row and wraps a long title without adding
metadata or parent breadcrumbs. Open issue details for all metadata and parent
relationships. Epic summaries retain their rich content. Phone and tablet rows
retain 44 px touch targets ([ADR 0065](adr/0065-keep-web-board-issue-rows-title-focused.md)).

Issues without an epic sit in a last `No epic` lane. `Tab` folds the selected issue's epic: its cards leave the board and each column shows how many it hides. `Shift-Tab` folds every epic, or unfolds them all when one is folded. The epic's own issue is the lane header, not a card; selecting it highlights the lane.

The epics form the first column of the board: the rail cells in the rail design, the header rows in the rows design. `Left` and `Right` (`h` `l`) move between the epic column and the status columns inside the selected lane, and skip a column where the lane has no card. `Right` from an epic goes to the lane's card in the first column that has one. `Up` and `Down` (`j` `k`) move through the cards of the column and cross into the next lane at a lane's edge, passing the epic headers. In the epic column they go to the epic above or below, which is how you change lane; the lane without an epic is the last stop. `gg`, `G` and the page keys move over all the cards of the column. `}` selects the next epic, and `{` selects the epic of the current lane, then the epic before it. A selected epic shows in the detail pane.

Completion counts every issue under the epic in the project, closed ones included, so a filter never changes it. Lanes come in order of the most urgent open issue in them. A project without epics shows the plain board in every design.

A row separates four facts: the column is the stored status, `blocked by X` names an open blocker, `dispatch: stage` comes from the `dispatch:<STAGE>` label, and `blocks N` counts the issues that wait on this one. In single-project mode IDs drop the project prefix.

| Keys | Action |
|------|--------|
| `h` `l`, `Left` `Right` | Move between the epic column and the status columns, in the lane |
| `j` `k`, `Up` `Down` | Move between the column's cards, or between epics in the epic column |
| `{` `}` | Go to the previous or next epic |
| `v` | Switch the epic design: rail or rows |
| `Tab` | Fold or unfold the selected issue's epic |
| `Shift-Tab` | Fold all epics, or unfold them all when one is folded |
| `f` | Show only the selected issue's top-level branch, or the whole board again |
| `c` | Show or hide the closed column (status swimlanes). Showing it clears an open or ready filter set in the tree, so closed issues appear |
| `0`, `$`, `gg`, `G` | First card, last card, top, bottom |
| `Enter` | Open the card in the detail pane |
| `o`, `i`, `C` | Toggle `status:open`, `status:in_progress` or `status:closed` in the query bar. Keys combine, so `o` then `i` shows both. `C` also shows the closed column. `Esc` clears the filter |
| `r` | Show ready issues |
| `z`, `Z` | `z` folds the focused column into a rail, so its cards leave the board and the other columns get the width. The focus moves to the next column, and moves skip the rail. `Z` unfolds every folded column. One column always stays shown |
| `/`, `n` `N` | Search, next and previous match |
| `e` | Hide or show empty columns |
| `y` | Copy the issue ID |
| `Esc` | Back to the tree |

In the board, `g` waits for the second `g`. Return to the tree before pressing
`g` to open the dependency graph. Digits `1`-`9` keep their header shortcuts.
The removed inspector has no `Ctrl-J` or `Ctrl-K` bindings (ADR 0017).

## Dependency graph

`g` opens the blocking neighbourhood of the issue under the cursor: what blocks it, and what it blocks. `j` and `k` move, `Enter` opens the selected issue in the detail pane, and `Esc` returns to the tree.

## Memory Beads preview

The [Memory Beads integration preview](https://blog.gascity.com/posts/extending-beads-memories-versions-and-the-wire-protocol/) uses a new graph workspace format. Create a **new** workspace with the preview build of `bd`. Do not point it at an existing Beads project.

With that `bd` binary on `PATH`, run:

```bash
b9s memories --project /path/to/new/graph-workspace
b9s memories --project /path/to/new/graph-workspace --id policy
b9s memories --project /path/to/new/graph-workspace --print
```

`--id` prints one Memory by short ID (`policy`), local ID (`beads/policy`),
or canonical ID. It reads that exact record and its current incident Links,
including incoming citations and owned outgoing Links, without listing the
workspace or traversing the graph. This works even when the full inventory
exceeds the CLI limit. Linked endpoints appear by ID because b9s does not
read other records for their titles. A missing ID, a non-Memory record or
an incompatible response fails with a diagnostic. Reads have a two-minute
deadline. Without `--id`, printed output still reads the complete inventory
and each Memory's incident Links.

A released `bd` lacks the graph commands, and b9s says so instead of showing its usage error. To run the preview without changing `PATH`, use `scripts/memory-preview`. It reads the workspace from `B9S_PREVIEW_WORKSPACE` (default `~/Documents/b9s-memory-poc`) and the preview `bd` from `<workspace>/.memory-preview/bin/bd`:

```bash
scripts/memory-preview bd memories --format records-json   # the preview bd
scripts/memory-preview b9s                                 # main TUI, then M
scripts/memory-preview b9s memories --print                 # scripted Memory reads
scripts/memory-preview b9s web --no-token                   # browser view
```

It rebuilds b9s from its own checkout on every run, so it never runs a stale copy. It clears the environment to a short allowlist, and it refuses any workspace that is not an embedded, ready graph store, so the preview cannot reach a shared Beads database. It sets `XDG_CONFIG_HOME` to `<workspace>/.memory-preview/config`, replacing inherited personal configuration.

On a terminal, the first command opens a read-only Memory browser. The left pane lists every Memory, and the right pane shows the selected Memory's body, its version token and its informational Links. `→` is an outgoing Link and `←` is an incoming Link, including citations from Issues. Links have no effect on scheduling. b9s reads a Memory only when you select it.

| Key | Effect |
|-----|--------|
| `j` / `k` | Move in the list, or between Links in the detail pane |
| `Enter`, `l`, `Tab` | Open the detail pane |
| `Enter` on a Link | Follow a Link to another Memory. For an Issue, b9s names the `bd show` command |
| `Esc`, `h` | Go back |
| `Ctrl+D` / `Ctrl+U` | Scroll the body |
| `v` | List the versions bd retains. `Enter` reads the selected version |
| `/` | Literal search over title and body. There are no synonyms |
| `q` | Quit |

The versions list holds only what bd retains, not full history. A retained version is labelled "not current". Its outgoing Links are those of that version, and its incoming Links come from the current graph.

### Graph views

In regular b9s, press `M` to open Memory wires for the current graph workspace. Wires are the only terminal relationship layout. `M`, `q` or `Esc` returns to the issue view and preserves its selection and marks. `Ctrl+\` clears marks in the issue view.

Selection highlights linked records and their directed wires. `[` and `]` page endpoints. The lower panel lists all relationships of the selected bead, including endpoints on other pages. `Tab` changes between Issues and Memories.

`A`, `O` and `C` select all, open or closed Issues. Memories remain visible because they have no lifecycle status. `/` searches literal IDs, titles and bodies. Press `Enter` to hide nonmatching beads, or submit an empty search to restore them. `\` expands the selected bead's detail to the full screen and restores the view when pressed again. `J` and `K` scroll expanded details.

`2` selects focus wires directly. `1` opens the Memory list and retained versions. The main application reuses the loaded graph. The standalone `b9s memories` command remains available for scripted reads and direct list access.

Availability depends on the current project's ready Memory graph metadata and the `bd` executable on `PATH`. b9s asks that `bd` for its help output, never its version, and remembers the answer per binary. When either is missing, `M` still works and says why in one line, for example `Memories unavailable: bd at /opt/homebrew/bin/bd has no Memory Beads support`, and b9s shows no MEMORY LINKS column. The web **Memory** tab shows the same reason, and `b9s memories` prints it and exits with status 2. Run `b9s --reprobe` (or `b9s memories --reprobe`) after replacing `bd` in place. Set `B9S_MEMORY=off`, or `memory: off` in the config file, to turn Memory views off. A graph workspace still shows its Issues. No setting turns them on against a `bd` that lacks them. b9s also checks actual read results, not release or branch names. A future release with the same compatible commands and data format works without a version allowlist. Missing commands, disabled Memories, access failures, connection failures, timeouts and incompatible data receive distinct explanations with the original diagnostic. `r` retries a failed read in the integrated view.

| Key | View |
|-----|------|
| `2` | **Focus wires.** Issues on the left and Memories on the right. Only the selected record's cross-column Links have wires. The lower strip includes all its Links |
| `j` / `k`, `Home` / `End` | Move through all records, including collapsed ones |
| `Tab`, `h` / `l` | Change side |
| `Shift+Tab` | Collapse or expand unrelated context. All context shows by default |
| `[` / `]`, `PgUp` / `PgDn` | Page endpoints when relevant records exceed the available height |
| `J` / `K` | Scroll the lower detail strip, or the detail panel when it is open |
| `Enter`, click | Open the selected record, Issue or Memory, in a detail panel beside the wires |
| `d` | Show or hide the detail panel, as `d` does for the tree detail |

The detail panel works like the tree's detail. It shows the record's title, its Links numbered `1` to `9`, and its body. The panel follows the cursor as you move through the wires. `1`-`9` follow a Link to the record at its other end, and `Backspace` goes back. `\` expands the panel to the full screen. `Esc` or `d` closes the panel and returns to the wires. Press `Esc` again to leave Memory wires. Below 100 columns the panel takes the full width.

All records show by default, and the columns scroll with the selection. When the graph exceeds the terminal height, `Shift+Tab` collapses unrelated runs into counted context rows, so selected records and their linked endpoints take priority. Press `Shift+Tab` again to show the surrounding records. Endpoint paging makes every relevant record reachable even when those alone exceed the screen height.

Wires use the native follows, cites and related Links. The blocking Type connects Issues only and reads source **depends on** target. Each kind draws as the UML connector the web graph uses, in heavy box strokes, and the legend under the wires names it: follows `┅┅▷` (realization), depends on `┅┅>` (dependency), cites `━━>` (directed association) and related `━━━` (association, no head). Each Link has its own run, in its own colour, with its UML head and, on terminals of 80 columns or more, its kind word, for example `━━ cites ━━>`. The vertical trunk only joins the runs to the selected record. The Links list uses the same lines, for example `╌╌ follows ╌▷` and `◁╌ followed by`. Same-kind Links appear in the detail strip. Memories have literal titles and bodies, without inferred status or supersession. Focus wires require at least 48 columns and 10 content rows. Smaller terminals show a resize hint.

See [the test procedure](testing.md#memory-preview-terminal-checks) for bounded checks against the isolated preview.

### Browser constellation

The relationship graph is in **Memory** in `b9s web`. `M` opens it, as in the terminal, and `M` again returns to the tree. Orange circles represent Issues. Cyan rounded rectangles represent Memories. Native titles and IDs identify each record. Arrowheads meet the shape boundary and show stored direction. Each Link kind is drawn as its UML connector (ADR 0048): follows is a realization (dashed line, hollow triangle), depends on a dependency (dashed line, open arrow), cites a directed association (solid line, open arrow) and related an association (solid line, no head). Labels and colours repeat the kind, and the legend shows each connector. **Labels** (or `l`) hides and shows the Link labels. The **Line** − and + buttons set Link thickness from 1 to 6 px. Select a record, or a Link label, to open it in the same detail panel the tree uses: a side panel on a wide screen and a bottom sheet on a phone. A record shows its ID, title, kind and status pills, Type and version, numbered Links with direction and the far record, then its body. A Link shows its exact Type, available note and both ends. The panel takes the tree detail keys: `1`-`9` follow a numbered Link, `Backspace` returns to the record before it, `n` and `p` step through records, `\` toggles full width (full height on a phone), `c` copies the ID, and `Esc` closes it. `d` hides the detail and shows it again: with nothing selected, it reopens the record or Link last closed. **Show in tree** opens an Issue in the tree detail. Hover or focus highlights neighbours while unrelated records remain readable. The **Unselected opacity** slider, with its value beside it, sets how far records outside the selection fade, from hidden (0%) to full strength (100%). Links fade a little further than cards. The Type filter changes visible Links without moving records. Drag a record to move it, and its Links follow. A tap or click without movement still opens it. Drag the background to pan. The canvas fills the view below the toolbar. The − and + buttons in the canvas corner zoom out and in, with the zoom level between them. On a keyboard, `+` (or `=`) zooms in, `-` zooms out and `f` fits the whole graph. The mouse wheel and a trackpad pinch zoom toward the pointer, and a two-finger pinch zooms on a touch screen. **Fit** shows the whole graph and **Fit neighbours** the selection. The server serves the graph cached by the project load, with no `bd` call per browser request.

Use the **Record** picker to bring any record into view at readable size, including on a phone. [Watch the implementation evidence](videos/native-memory-relationships--feat-bd-87qs-memory-beads.mp4).

The web **Layout** selector offers **Network**, **Radial** and **Columns**. Network is the default and packs connected records into both dimensions. Radial arranges records in rings. Columns groups records by kind. Each layout initially fits the graph. **Fit** restores the overview, and **Fit neighbours** frames the selected record and its immediate neighbours. Selection, Type filtering and dragged positions are kept until you change the layout or the project data changes. At overview scale, beads show readable IDs. Zoom in or select a record for its title and body.

### Use the preview bd in your own repository

Plain `b9s` shows Memories when two things hold in the folder where you start it: the project is a ready graph workspace, and the `bd` on `PATH` is the preview build. The steps below make both true for one repository, without changing `bd` anywhere else on your machine.

```
  cd my-repo ──▶ direnv loads .envrc ──▶ PATH: .memory-preview/path/bd first
                                              │
       b9s (your latest go install) ──────────┤
                                              ▼
                    preview bd ──▶ .beads (graph workspace, embedded)
```

**1. Build the preview `bd`.** Check out the pinned integration revision in a separate source directory, then build into the repository:

```bash
git clone https://github.com/versioned-beads/beads.git ~/src/beads-preview
git -C ~/src/beads-preview checkout 1f3466b5dfcb8c76ecb9ceaf4b847df695131f96
mkdir -p my-repo/.memory-preview/bin my-repo/.memory-preview/path
CGO_ENABLED=1 go build -C ~/src/beads-preview -tags gms_pure_go \
  -o "$PWD/my-repo/.memory-preview/bin/bd" ./cmd/bd
ln -s ../bin/bd my-repo/.memory-preview/path/bd
```

The `path` directory holds only `bd`. Do not put `.memory-preview/bin` itself on `PATH` if it also holds a `b9s` binary, because that copy then hides the `b9s` you install with `go install` or `make install`.

**2. Keep local files out of git.** Add these lines to `.git/info/exclude` (or `.gitignore`):

```text
/.memory-preview/
/.beads/
.envrc
```

**3. Add `.envrc`** at the repository root:

```bash
# Every bd started in this folder is the Memory-capable preview. The release
# bd refuses the graph store (newer schema), and shared-server credentials
# from other projects do not apply here. b9s stays your latest install.
PATH_add .memory-preview/path
export BEADS_DIR="$PWD/.beads"
export BEADS_DOLT_AUTO_START=0
unset BEADS_DOLT_PASSWORD BEADS_DOLT_READ_USER BEADS_DOLT_READ_PASSWORD
```

Run `direnv allow` once. Your shell needs the direnv hook (`eval "$(direnv hook zsh)"`).

**4. Create the graph workspace.** Only in a folder with no `.beads` yet. The preview cannot read or convert an existing Beads project, and the release `bd` cannot read the result:

```bash
env -u BEADS_DIR bd init --graph-mode link --scope-url http://127.0.0.1:8765/my-repo/
bd status --graph --json
```

Init refuses with `not_authority` while `BEADS_DIR` points at a `.beads` that does not exist yet, so unset it for this one command. Init also writes an `AGENTS.md` and installs git hooks plus a Claude Stop hook. Add `--skip-hooks` to leave the hooks out, and delete or commit `AGENTS.md` as you prefer.

The scope URL is a permanent identity, not a server, and the store records the absolute path of the workspace. Do not move the folder after init.

**5. Check and run.**

```bash
which bd b9s      # bd: my-repo/.memory-preview/path/bd, b9s: your install
bd remember "first Memory"
b9s               # Issues in the tree, M for Memories
```

If `M` says the `bd` has no Memory Beads support, `PATH` still finds another `bd`: leave the folder and enter it again, or run `direnv allow`. After you rebuild `bd` in place, run `b9s --reprobe` once.

Two rules keep the preview contained: never run the release `bd` against this `.beads` (it stops with `schema version mismatch`, and `--ignore-schema-skew` is not a fix), and never point this workspace at a shared Dolt server.

### Startup troubleshooting

On a Dolt server, b9s first shows the issues that are not closed and the epics, then reads the closed issues in the background. Until that read finishes, the footer shows `reloading`, and closed counts, a `status:closed` filter and the closed board column are empty. See [ADR 0064](adr/0064-show-the-first-page-before-the-full-read.md).

If the regular b9s project reports `Access denied for user 'bd_b9s'`, load that project's credential environment. A shell inherited from another workspace can hold a different `BEADS_DOLT_PASSWORD`. From the b9s checkout, `direnv exec . b9s` runs with the project's approved environment.

If the Memory POC reports a schema mismatch, the release `bd` is first on `PATH`. Set up the folder as in [Use the preview bd in your own repository](#use-the-preview-bd-in-your-own-repository), or run `scripts/memory-preview b9s` from this feature checkout. It selects the pinned preview `bd` and rebuilds this checkout's viewer. Plain `b9s` uses the binaries on your shell's `PATH`, which may belong to the released schema. Do not bypass the schema check or migrate the preview store to fix a launch command.

### Memory Links in regular b9s

Opening a graph workspace with plain `b9s` loads its Issues from the workspace's record inventory, because a graph workspace refuses `bd export`. The Memory graph takes one more `bd` read per group of linked Issues, so b9s reads it only when you ask for it: when `M` opens the Memory view, or when an Issue detail is shown (`d`). While it reads, the view and the detail's MEMORY LINKS section show a progress bar, `Reading Memory Links ▰▰▱ 3/8`. The web Memory tab and Issue detail do the same. After a change to the workspace, b9s reads the graph again and keeps the old one on screen until the new one arrives. The tree's **MEMORY LINKS** column counts incident Memory Links, including those on epics. The column shows on terminals wider than 120 columns, and `|` shows or hides it. The Issue detail section lists incoming and outgoing Memory Links with direction, native title and available note. Regular web Issue detail includes the same relationships, with expandable Memory bodies. Once the graph is read, these sections use it without another CLI read, and the MEMORY LINKS column appears.

`--id` and `--print` print Memories instead, as does any run whose output is not a terminal. b9s does not edit Memories. The preview CLI currently limits an inventory to 1,000 Beads, and b9s refuses an incomplete one. See [ADR 0038](adr/0038-show-the-decision-graph-from-one-graph-read.md).

## Command prompt

`:` opens a prompt at the bottom of the screen, as in k9s. Type an alias and press `Enter`. `Tab` accepts the suggestion, and `Backspace` on an empty prompt closes it.

| Command | Aliases | Effect |
|---------|---------|--------|
| `:epic` | `:epics`, `:ep` | Show only epics |
| `:feature` | `:features`, `:feat`, `:ftr` | Show only features |
| `:task` | `:tasks` | Show only tasks |
| `:bug` | `:bugs` | Show only bugs |
| `:chore` | `:chores` | Show only chores |
| `:issues` | `:all` | Show every type again |
| `:project` | `:projects`, `:proj` | List the databases on the Dolt server |
| `:forget <number>` | | Forget the recent project on header key `1`-`9` |
| `:mouse` | | Hand the mouse to the terminal, or take it back |
| `:layout` | | Stack the detail pane below the tree, or put it back to the right |
| `:wrap` | | Wrap long titles onto extra lines, or truncate them again, as `v` does |
| `:agents` | `:agent`, `:ag`, `:sessions` | Agent sessions across projects. See [Agent fleet](#agent-fleet-and-git-log) |
| `:xray` | `:x` | Live sessions by project and task |
| `:pulse` | | Fleet activity over the last six hours |
| `:commits` | `:commit`, `:log`, `:git` | The git log with issues and agents |
| `:branch <id>` | | Select the issue and show only its top-level branch, as the first `f` does. The short id shown on screen works too |

## Steering b9s from another program

`b9s ctl branch <id>` tells a running b9s to select an issue and show only its top-level branch. Inside tmux it steers the b9s in the caller's tmux window, and fails when there is none. Outside tmux it steers the only running b9s. `--pane %N` names one explicitly.

```bash
b9s ctl branch bd-rn0w.3
b9s ctl --pane %118 branch bd-rn0w
b9s ctl branch --if-known follow-up bd-rn0w.3 bd-x1
```

When the issue is not loaded yet, for example straight after `bd create`, b9s shows `Waiting for <id> to load` and applies the request on the next reload. It gives up after five seconds.

`--if-known` takes candidate ids in priority order, such as every word of a sentence that looks like an id. b9s shows the first one it has loaded and ignores the others without waiting or touching the status line. Nothing happens when it knows none of them, so a caller can pass guesses, or ids from another project.

Each b9s registers in `~/.local/state/b9s/instances` (or `$XDG_STATE_HOME/b9s/instances`, or `B9S_CONTROL_DIR`), a directory only you can read. See [ADR 0023](adr/0023-steer-a-running-b9s-through-a-control-socket.md).

**Claude Code.** One hook script, registered for two events, keeps the b9s beside Claude on the issue at hand. It does nothing outside tmux or when no b9s shares the window.

| Event | Trigger | Request |
|---|---|---|
| `UserPromptSubmit` | A prompt that names issues, such as `/goal agent-swarm-4ff8 ...` | `branch --if-known` with every id-shaped word |
| `PostToolUse` on `Bash` | `bd create` | `branch <id>`, with the id read from the output |
| `PostToolUse` on `Bash` | `bd update <id> --claim` or `--status in_progress` | `branch --if-known <id>` |

## Projects

`P` shows the project header and starts its filter. Type to narrow the projects,
use `Up` and `Down` to choose, then `Enter` to open. `Esc` cancels.
Reopening the filter with `P` starts with an empty query and all projects.
The filter owns every key while it is open, including letters and digits that
otherwise switch views or projects.
Count and issue refreshes preserve the filter and its selection.
Close Help, tutorial or database health before using `P`.

The header lists the project b9s started in and up to nine projects you opened recently, on the keys `1`-`9`. A project b9s has not seen yet is added as `1`, and a project already in the list keeps its number, so switching never renumbers the header. A local project is identified by its resolved checkout path and host. Opening the same checkout after its database changes updates its entry in place. Symlink aliases share that entry. Projects without a checkout use their Dolt host and database, so an entry opened through `:project` can share a row with a checkout on the same database. `0` combines the issues of every Dolt project in the list into one read-only view. b9s does not scan folders for projects. A recent project whose server or tunnel is down stays in the header and shows `✗` in place of its issue counts. A recent project whose database refuses the startup project's Dolt user stays out of the header for that session. It stays in `recent_projects` and comes back when b9s starts as a user with access to that database. The counts come from the checkout's configured source, never from a JSONL export beside a Dolt checkout. See [ADR 0008](adr/0008-list-recent-projects-instead-of-discovered-folders.md) and [ADR 0015](adr/0015-hide-recent-projects-the-startup-user-cannot-read.md).

When matching by checkout path, b9s resolves symbolic links so a linked folder and its target share one recent slot and header row. If the path cannot be resolved, b9s compares cleaned paths, so a missing folder keeps its identity.

`:project` lists the Beads databases that the startup project's Dolt user can read. Move with `j` and `k` and press `Enter` to open one. A database without a local checkout opens read-only, because writes run `bd` inside a checkout. See [ADR 0007](adr/0007-read-shared-beads-through-one-select-only-catalog-account.md).

To forget a recent project, type `:forget 2` with its current header number.
This removes the entry from `recent_projects` and the header, then renumbers
the remaining rows. It does not change the project's files or database.
The command works while that project's server is unreachable, so later header
count refreshes do not wait for it. A count refresh already running can still
finish. Switch to another project before forgetting the active project.
`lock_recent: true` prevents forgetting. The save preserves other settings and
their YAML comments, and keeps entries another window added. Another open
window can save its own copy of the forgotten entry again. Opening the project
again also adds it to the recent list.

b9s loads a project before it replaces the one on screen. While it loads, the status line shows `Opening <name>…` and `Esc` cancels. If the project cannot be opened, you stay where you were and a popup names the reason:

| Reason | Example |
|--------|---------|
| Not a Beads project | the folder has no `.beads` directory |
| Server unreachable | the Dolt server or SSH tunnel is down |
| Access denied | the Dolt user may not read that database |
| Not a Beads database | the database has no `issues` table, or does not exist |
| Unreadable | no issues file or Dolt configuration could be read |
| Timed out | the project did not open within 10 seconds |
| bd not found | the project uses embedded Dolt, and `bd` is not on `PATH` |

Press `r` in the popup to retry. When the folder b9s starts in cannot be opened, b9s opens the recent project that last opened successfully and shows the same popup. With `--no-fallback`, or without a terminal, it exits with status 1 instead, so a script never acts on the wrong project. See [ADR 0012](adr/0012-open-a-project-before-replacing-the-visible-one.md).

## Agent fleet and git log

`:agents` shows every Claude Code and Codex session that wrote its transcript in the last 48 hours, across all projects, like `:pods` in k9s. With `fleet.pods` set, Omnigent lane pods join the list. `:xray` groups the live sessions by project and Beads task, `:pulse` shows the fleet over the last six hours, and `:commits` shows the active project's git log with each commit's issue and the agent that made it. `Tab` cycles the four views. `q` or `Esc` goes back one level and closes the fleet from a root view. `:` takes the fleet commands and any other b9s command, which closes the fleet first.

b9s reads the transcripts under `~/.claude/projects` and `~/.codex/sessions` and never writes to them. It matches a session to a tmux pane by window name, then by working directory. A session with a pane, or one that wrote in the last 30 minutes, is live. A live session is `Running`, `Waiting` once the model finished its turn, `Idle` after 5 quiet minutes and `Failed` after an API error. The task comes from a `bd update <id> --claim` in the session, a lane prompt or the branch name.

The fleet draws under the same header as the issue views: logo, projects, key hints and the type legend. The function keys keep their issue meaning inside it. `F1`-`F4` close the fleet and show one type, and `F5` closes it and reloads ([ADR 0069](adr/0069-open-the-fleet-from-commands-and-keep-function-keys-for-issues.md)).

The fleet follows the header's project. With a project active, the agents, xray and pulse views show its sessions and the commits view its git log. Under All (`0`) they show every project and the merged log of every recent project with a checkout. In the agents, xray, pulse and commits views, `1`-`9` and `0` switch the project as they do in the header, and the fleet stays on screen.

| View | Key | Effect |
|------|-----|--------|
| Agents | `Enter`, `l` | Open the session's log |
| Agents | `c` | Show the context the session has loaded |
| Agents | `d` | Describe the session: ids, paths, model, tokens |
| Agents | `a` | Switch the tmux client to the session's pane |
| Agents | `Ctrl-K` twice | Send `Escape` to the pane, which stops the agent's turn |
| Agents, xray | `t` | Close the fleet and select the session's task |
| Logs | `T` | Close the fleet and select the session's task |
| Agents | `s` | Sort by activity, context, project or state |
| Logs | `1`-`5` | All events, messages, tools, errors, `bd` commands |
| Logs | `s` | Autoscroll: follow new events |
| Logs | `w` | Wrap long lines onto more rows |
| Logs | `t` | Show or hide the timestamps |
| Logs | `f` | Full screen: hide the header, breadcrumbs and hints |
| Logs | `c` | Copy the log, as filtered, to the clipboard |
| Logs | `Ctrl-S` | Save the log, as filtered, to `$TMPDIR/b9s-logs/<session>-<time>.log` |
| Logs | `C` | Show the context the session has loaded |
| Logs | `x`, `Enter` | Expand the event's full text |
| Logs | `i` | Type a line into the session's pane and press `Enter` |
| Context | `Enter` | Fold a layer, or open a file |
| Context | `w` | List the other sessions that loaded the same file |
| Context | `D` | Show what changed in a file since the session loaded it |
| Commits | `Enter` | Open the commit: files, diff, issue and the agent that made it |
| Commits | `U` | Show the git author in place of the agent |
| Commits | `b` | All branches, or `HEAD` only |
| Commits, commit | `c` | Copy the full hash |
| Commits | `r` | Read the log again |
| Commit | `l` | Open the log of the agent that made the commit |

The context view splits the window into instructions, memories, skills, task, files read, tool output, conversation, and system and tools. The token count of the window comes from the transcript's last usage record. The share of each file is an estimate of four characters per token, and the rest of the window counts as system and tools. A file that changed after the session loaded it shows `⚠ changed`, because the session still works from the old text.

The commit log draws its own lane graph from `git log --topo-order` and caps it at 14 cells. A commit without a `Refs:`, `Closes:` or `Fixes:` trailer shows `⚠ no Refs`. The agent column names the session that worked in the same project while the commit was made. See [ADR 0067](adr/0067-read-agent-sessions-from-transcripts-and-tmux.md).

### Fleet in the browser

`b9s web` has a Fleet tab with six views of the same sessions:

| View | Shows |
|------|-------|
| Board | Every session as a card, grouped by project, with its state, task and context fill |
| Agent page | One session: its log with filters, its context stack and its model |
| Context matrix | Which session loaded which source, with stale copies outlined |
| Constellation | Sessions and the sources they share, drawn as a graph |
| Timeline | One lane per session over the last hours, with its commits |
| Project treemap | Projects sized by open work, with live agents per project |

The API is `/api/agents`, `/api/agent`, `/api/agent/log`, `/api/agent/context`, `/api/fleet`, `/api/context-matrix`, `/api/commits` and `/api/timeline`, all read-only. A server started with `--public` refuses them with 403 and shows no Fleet tab, because transcripts hold local paths and prompt text.

## Data sources

b9s reads the `.beads` directory of the current folder, or the one in `BEADS_DIR`. When it finds more than one source, it uses the first of these:

| Source | Found through |
|--------|---------------|
| Dolt server | `.beads/metadata.json` with `"dolt_mode": "server"` |
| Proxied Dolt server | `.beads/metadata.json` with `"dolt_mode": "proxied-server"`, as in Gas City workspaces and rigs |
| Embedded Dolt | `.beads/metadata.json` with `"dolt_mode": "embedded"`, the default of `bd init` |
| SQLite | `.beads/beads.db`, from older `bd` versions |
| JSONL | `.beads/issues.jsonl`, also in linked git worktrees |

A configured Dolt server always wins, even over a newer JSONL file. If b9s cannot connect to it, b9s falls back to SQLite and then JSONL. `D` shows the active source and the connection error while the header is visible.

b9s reads embedded Dolt (`bd init` without `--server`) by running `bd export` in the project, so it needs `bd` on `PATH` and nothing else. It never opens the store itself, so your own `bd` writes never wait for b9s. An `issues.jsonl` beside the store is never read in its place, and b9s does not fall back to it when `bd` fails. See [ADR 0025](adr/0025-read-embedded-dolt-through-bd-export.md). It checks the store files every `refresh.poll_interval` and reloads after each `bd` write.

A project that several agents or machines write to at once is better served by a Dolt server. [Migrating embedded Dolt to a server](embedded-to-server-migration.md) explains the move.

### Dolt connection

b9s takes the Dolt user and database from `metadata.json` and the password from `BEADS_DOLT_PASSWORD`. It finds the server's address the way bd does, so both always read the same server. The host comes from `BEADS_DOLT_SERVER_HOST`, then `metadata.json`, then `dolt.host` in `config.yaml`, else `127.0.0.1`. The port comes from `BEADS_DOLT_SERVER_PORT`, then `.beads/dolt-server.port` (the port of a server bd started), then `listener.port` in the Dolt data directory, then `dolt.port` in `config.yaml`, then `dolt_server_port` in `metadata.json`. For a remote host b9s ignores the port file and defaults to 3307, as bd does. In shared server mode (`BEADS_DOLT_SHARED_SERVER`) the port file is `~/.beads/shared-server/dolt-server.port`, with 3308 as the default. It sends that password only to a loopback address or to an exact `host:port` listed in `B9S_TRUSTED_DOLT_ENDPOINTS` (comma-separated), so a cloned repository cannot choose where your password goes. See [ADR 0013](adr/0013-trust-dolt-endpoints-before-sending-environment-credentials.md).

For an `i/o timeout` at a loopback address, the Try steps also explain that an SSH tunnel on that port may be stale. If you use a tunnel, restart it. For the osenco setup, for example, run `launchctl kickstart -k gui/$UID/com.osenco.dolt-tunnel`.

### Proxied Dolt server

In proxied-server mode bd runs a loopback proxy in front of a private Dolt server for each store. b9s connects through that proxy as bd does: as `root`, without a password, on the port in `proxy.pid` under the proxy root. The proxy root is `BEADS_PROXIED_SERVER_ROOT_PATH`, else `root_path` in `.beads/proxied_server_client_info.json`, else the Dolt data directory. When no proxy is running, b9s tries `listener.port` in that directory's `config.yaml`. It never sends `BEADS_DOLT_PASSWORD` to a proxied store.

### Live reload

b9s polls the Dolt working-set hash every 500 ms by default, so changes from `bd` or another agent appear by themselves, uncommitted ones included. JSONL files reload on filesystem events, with polling on network filesystems where events are unreliable. A reload from a Dolt server reads only the issues that changed since the last one, and reads everything again every five minutes. `Ctrl-R` or `F5` reloads everything at once.

## Configuration

b9s reads `~/.config/b9s/config.yaml`, or `$XDG_CONFIG_HOME/b9s/config.yaml`. Every key is optional:

```yaml
clipboard: auto         # auto, system or osc52
ui:
  mouse: true             # capture mouse for wheel scrolling; :mouse saves the choice
  board_epics: rail       # rail or rows; v switches
  date_order: auto        # auto, dmy or mdy: day or month first in dates (T)
  sort:
    field: created      # priority, created, updated, title, status, type, deps or deferred
    direction: desc     # asc or desc; leave out for the field's natural order
refresh:
  poll_interval: 500ms  # Dolt hash polling; at least 100ms; restart b9s after a change
  idle_poll_interval: 5s  # polling after 2 idle minutes or without focus; 30s after 15 minutes
lock_recent: false      # true freezes the list below
recent_projects:        # b9s maintains this list; edit it to remove an entry
  - name: b9s
    database: b9s
    host: 127.0.0.1:3306
    path: /Users/me/src/b9s   # empty for a database without a local checkout
# attachments:          # absent by default; see Attachments
fleet:
  omnigent:
    enabled: false
    url: "https://omnigent.example" # Omnigent server URL
  pods:                 # Omnigent runner hosts in :agents and web; off by default
    enabled: false
    context: ""          # kubectl context; empty uses the current one
    namespace: ""
    selector: ""         # empty selects Omnigent managed sandbox hosts
```

To read lane sessions, set `fleet.omnigent.enabled` and `fleet.omnigent.url`,
and provide an Omnigent bearer token in `B9S_OMNIGENT_TOKEN` when starting
b9s. The identity needs read access to the lane sessions. b9s reads session
summaries and conversation items through the Omnigent API. The log and
context show the items the API exposes. Token sizes are estimates, and the
API does not necessarily expose the full model prompt or context window.
Session discovery uses titles in the form `lane: project/task` and their
child sessions.
The session page labels a pull request as mentioned when its conversation
explicitly names the URL or a `gh pr create` or `gh pr view` call returns
the URL. This is conversation evidence, not a check of the pull request's
current state. A missing mention does not mean that no pull request exists.

For runner hosts, install `kubectl` and grant read access to Pods and their
logs in the selected context and namespace. The default selector is
`app.kubernetes.io/managed-by=omnigent,omnigent.ai/role=sandbox-host`.
It can include hosts that do not run a lane. The agent classifier is shown
when the Pod supplies it. Pod logs are host logs, and do not provide the
individual session's conversation or context.

`clipboard: auto` tries the system clipboard utility first and falls back to
OSC 52 when that utility returns an error. `system` uses only the system utility.
`osc52` sends copies directly to the terminal, which can reach your local
clipboard through SSH or a container. The choice does not depend on `DISPLAY`.
Existing configurations without this key use `auto`.

OSC 52 requires stdout to be a terminal and `TERM` to differ from `dumb`.
Your terminal must support OSC 52 and permit clipboard writes. GNU screen
receives DCS-wrapped chunks. The base64 payload is limited to 74,994 bytes.
Larger copies report an error without writing a partial clipboard.

The TUI polls at `poll_interval` while you use it. After two minutes without a key or mouse event, or while the terminal reports that it has lost focus, it polls at `idle_poll_interval`. After fifteen minutes it polls every 30 seconds, or at `idle_poll_interval` when that is longer. The first key after an idle period polls at once, so the screen is current before you act on it. Changes made by others while you are idle therefore show up after up to 30 seconds. `b9s web` always polls at `poll_interval`. See [ADR 0061](adr/0061-back-off-the-dolt-poll-while-the-user-is-idle.md).

`s` picks another sort for the current session only. The override survives reloads and is not saved, so the next start returns to the configured sort. If the file does not parse, for example because of an unknown sort field, b9s prints the config path and load error to stderr, starts with the defaults and never saves over it. Edit the named file to fix the error, then restart b9s. See [ADR 0010](adr/0010-take-tree-sort-from-user-config.md).

`pagerank` is not a supported sort field. A configuration that names it fails to load with an error listing the accepted fields. Choose one of the fields above.

### Hotkeys

`~/.config/b9s/hotkeys.yaml` (or `$XDG_CONFIG_HOME/b9s/hotkeys.yaml`) binds keys to `:` commands, in the shape of the k9s `hotkeys.yaml`. A k9s user can copy an entry and change only the command:

```yaml
hotKeys:
  open-epics:                    # any name; errors name it as hotKeys.open-epics
    shortCut: Ctrl-T             # F1-F12, Ctrl-<letter>, Alt-<char>, Shift-<letter or digit>, or one character
    description: Open epics      # footer and help text; optional, the command shows without it
    command: epic status:open    # a : command, as typed after :
  urgent:
    shortCut: Shift-U            # the key U
    command: issues label:urgent
    override: true               # needed because U is a built-in key
  chores:
    shortCut: F1
    command: chore
    override: true               # F1 is the epic key until you replace it
```

`command` is anything the `:` prompt accepts. A type command (`epic`, `feature`, `task`, `bug`, `chore`) or `issues` may carry query terms, and then the command replaces the whole query: `epic status:open` shows open epics, `issues label:ui` shows every type with that label. Without terms, a type command keeps the other terms of the query and swaps the type. The same terms work at the prompt, so `:task status:open` does what that hotkey does.

`Shift-<digit>` names the character a US keyboard sends for it (`Shift-0` is `)`), because a terminal reports the character and not the shift. `keepHistory` is accepted for k9s compatibility and has no effect, since the `:` prompt keeps no history.

Hotkeys lead the footer and fill the Hotkeys panel of the `?` overlay. They work in the list, tree and board, and stay quiet while a search bar, the `:` prompt, a popup or the help overlay owns the keys.

b9s checks the file at startup and refuses to start when an entry breaks a rule, printing each problem with the entry's name and exiting with code 2. A misspelt field (`shortcut` for `shortCut`) or a file of the wrong shape stops startup the same way. The rules:

- Every entry needs a `shortCut` and a `command`. A query term may use only the fields `id`, `title`, `status`, `priority`, `type`, `label`, `assignee` and `project`.
- Each key once. A built-in key, such as `x` or `F1`, needs `override: true`, and then the hotkey replaces the built-in on that key.
- Never rebindable: `Ctrl-C`, `Esc`, `Enter`, `Tab`, `Backspace`, `Space`, the arrow and paging keys, `j` `k` `h` `l` `G`, `/` `:` `?` and the backtick, and the digits.

b9s reads the file once at startup. See [ADR 0035](adr/0035-take-hotkeys-from-a-k9s-style-hotkeys-file.md).

### Environment variables

| Variable | Effect |
|----------|--------|
| `BEADS_ACTOR`, `BD_ACTOR` | Who `Ctrl-N` creates issues as, before `git config user.name` and `USER` |
| `BEADS_DIR` | The `.beads` directory to read, instead of the one in the current folder |
| `BEADS_DOLT_PASSWORD` | The password for the Dolt user in `metadata.json` |
| `B9S_TRUSTED_DOLT_ENDPOINTS` | Comma-separated `host:port` entries that may receive that password, besides loopback |
| `B9S_ATTACHMENTS_S3_ACCESS_KEY_ID`, `B9S_ATTACHMENTS_S3_SECRET_ACCESS_KEY` | Credentials for the `s3` [attachments](#attachments) backend |
| `B9S_DEBUG` | `1` writes debug messages to stderr |
| `XDG_CONFIG_HOME` | Where `b9s/config.yaml` and `b9s/hotkeys.yaml` live; the default is `~/.config` |

## Help and tutorial

| Keys | Action |
|------|--------|
| `?` | The help overlay with every key |
| `Ctrl-S` in the help overlay | Search the overlay by key or description. `Enter` keeps the filter, `Esc` clears it |
| `` ` `` | The interactive tutorial. Progress is saved between sessions |

## Phone and browser

`b9s web` serves the project in the current folder to a responsive browser app. It opens the project the same way `b9s` does and never falls back to another one: a server started in the wrong folder exits rather than show other data.

The app chooses a size class from the browser width. Phones use bottom navigation and sheets. Tablets use a left rail with the list and detail side by side. Desktop and wide monitors use a sidebar, hover states, context menus, drag on board cards and a detail pane beside the tree or board.

```bash
b9s web                        # 127.0.0.1:7979, pairing on
b9s web --filter 'status:open' # start every browser with a query
```

### Reaching it from a phone

**Tailscale is the supported route.** The server listens on loopback, and `tailscale serve` publishes that port to your tailnet over HTTPS:

1. Install [Tailscale](https://tailscale.com) on the computer and the phone, and sign both in to the same tailnet.
2. Run `b9s web` in the project folder. With `tailscale` on the `PATH` it prints a phone link on your tailnet name and the command below.
3. Run `tailscale serve --bg 7979` once. It keeps serving after a restart until you run `tailscale serve reset`.
4. Open the phone link, or scan the QR code that `b9s web` prints when `qrencode` is installed (`brew install qrencode`). This pairs the phone (see Pairing below).

Nothing outside your tailnet can reach the server, and Tailscale encrypts the traffic.

**A LAN address works, without encryption.** `b9s web --listen 0.0.0.0:7979` serves on every interface, pairing stays on, and the phone opens the printed `localhost` link with the computer's LAN address in place of `localhost` (`http://192.168.1.20:7979/pair?t=...`). That link and the session cookie then cross the network as plain HTTP, so anyone who can see the Wi-Fi traffic can take them and use the board as you. Use it only on a network you trust, and run `b9s web --new-token` afterwards to unpair every device.

**What it is not.** The phone app is a page in the phone's browser. It is not a native app and it does not work offline: every screen reads from and writes to the running `b9s web`. The computer that serves must stay on, awake and connected, with `b9s web` running. A laptop that sleeps with its lid closed takes the board away until it wakes. On macOS, `caffeinate -s b9s web` keeps it awake while it has power.

### Pairing

Every browser pairs once, by opening the link `b9s web` printed at start. The link sets a session cookie for 90 days. A browser that is not paired sees "This browser is not paired" and nothing else. `b9s web --new-token` replaces the secret and signs every device out. `--no-token` turns pairing off, and only on loopback addresses.

| Option | Effect |
|--------|--------|
| `--listen <addr>` | Address to serve on, default `127.0.0.1:7979`. Anything but loopback needs pairing |
| `--new-token` | Replace the pairing secret, which unpairs every browser |
| `--no-token` | Serve without pairing, loopback only |
| `--filter '<query>'` | Open browsers with this [query](#search) applied |
| `--dev-assets <dir>` | Serve the web UI from `dir` and reload open browsers when it changes. Loopback only, for development with `make web-dev` |
| `--debug` | Write a debug log to `.b9s/debug.log` |

Behind a login proxy, `b9s web --trust-header X-Forwarded-Email --owner you@example.com` replaces pairing: a request is served only when the proxy's header names the owner, and there is no link to open. Use it only where nothing but the proxy can reach the port. A hosted per-person board runs this way (`scripts/web/README.md`).

`b9s web --public` serves one project to anyone, with no pairing, and lets every visitor write. It exists for a disposable demo, such as `demo.b9s.osen.co` (`scripts/demo/README.md`, ADR 0029): the project switcher is gone, writes share a budget of 30 a minute, and `--banner "text"` with `--banner-link URL` shows one thin line above the board. Never point it at a real project.

`b9s web --projects-root <dir>` lists every Beads checkout directly under `<dir>` in the project sheet, after the recent projects. The recent list holds nine, so a server that should offer more projects than that needs this flag.

Add `--discover-dolt` to discover readable Beads databases on the startup project's Dolt server whenever the project sheet opens. It requires `--projects-root`, where it creates a checkout for each new database. Databases that disappear or deny reads leave the sheet on its next request. A transient discovery failure keeps the last list. Local checkouts keep their existing behavior. The server stays running, so browser sessions keep their CSRF value.

The database password never reaches the browser. The server reads the store and runs `bd`, and the browser only sends requests with its cookie and a CSRF header.

### Screens

| Screen | What it shows |
|--------|---------------|
| Tree | The TUI tree: epics, children, status glyphs, a second line with the status word, priority, type, assignee, age, progress, blockers, comment count and labels (choose them under Tree options) |
| Board | One column at a time on a phone, every column side by side on a wider screen, grouped by status, priority or type. Columns fold into rails, and epics show as cards, rows or a side rail |
| Search | The [query language](#search) with completions. Results update as you type, and Apply puts the query on the tree |
| Detail | A sheet over the list on a phone, half height until you scroll its text or tap its head; a pane beside the list on a tablet and a side panel on a desktop: fields, parent, children, blockers, Markdown text with rendered Mermaid diagrams, comments, and Status, Edit, Comment, Branch and More. Wide diagrams scroll sideways. Copy and Edit retain the source. |
| Graph | The chains of blockers and blocked issues around one issue, with parent, children and discovered-from |
| More | Projects, health, the write log, identity, pairing, board and tree options |

The chips under the header are the status filters and the Ready filter from the TUI, with counts. The type chips, Epic, Feature, Task, Bug and Chore, set `type:<name>` in the shared query. Tap another type to replace the type terms, including negated terms, while keeping other query terms. Tap the sole selected type again to clear it. Typed queries select the same chips, and the query survives a reload. Scroll the chip row sideways on a phone to reach every filter.

The tree pane has tree and flat list layouts. `t`, or a tap on its active tab, switches between them. The browser remembers this choice per project. A positive or negated `type:` predicate forces the flat list without changing that choice. Clearing the predicate restores the saved layout. The list has one row per matching issue, no parent context or indentation, and sorts across the hierarchy. Folding keys do nothing in the list.

The ● dot turns red when the live connection or the data source has a problem, and a banner then says the list shows the last snapshot.

### Gestures

| Gesture | Effect | TUI key |
|---------|--------|---------|
| Tap a row | Open the detail at full height | `Enter` |
| Tap ▾ or ▸ | Fold or unfold | `Tab` |
| Tap **Tree** while the tree shows | Show the flat list, and the tab reads **List**. Tap it again for the tree. From another view the tab opens the tree pane in the layout it last had | `t` |
| Double-tap ▾ | Fold the whole subtree | `h` / `l` |
| Short swipe right | Start, or stop when in progress | `S` |
| Long swipe right | Status picker. Closed asks for an optional comment, which b9s adds to each issue before it closes them, as `C` in the TUI close dialog does | `S` |
| Short swipe left | Close, with 5 s to undo | `K` |
| Long swipe left | Action sheet: edit, comment, defer, copy, focus, graph, mark, child, delete | `e` `c` `y` `f` `x` |
| Long-press a row | Mark it; then tap more rows | `Space` |
| Long-press while marking | Mark the range | `Ctrl-Space` |
| Pull down on the tree | Reload | `Ctrl-R` |
| Swipe left or right on the detail | Next or previous sibling | `n` / `p` |
| Scroll the detail up, or tap its head | Raise the half sheet to full height; a tap on the head switches back | `\` |
| Pull the detail down from its top | Full height goes to half, half closes | `Esc` |
| Drag the detail handle | Up: full height. Down: half height, then close | `Esc` |
| Tap a relation in the detail | Go there; `‹` goes back | |
| Browser Back, or `Backspace` | Step back: an open sheet closes first, then the previous issue, the closed detail and the previous view. Forward redoes it, but never reopens a sheet | `Esc` |
| Tap a column header on the board | Fold the column to its header, or open it again. The fold survives a reload, and the chips choose which columns show | `z` |
| Tap `Z unfold`, or **Unfold all columns** under the ⚙ chip | Unfold every column | `Z` |
| Tap a lane header's title | Fold or unfold that lane | `Tab` |
| Tap a lane header's ▾ or epic ID | Open the epic | `Enter` on the epic |
| Long-press a card, then drag | Drop it on another column | |
| Tap the project name | Project sheet | `1`-`9`, `0` |
| Tap the ● dot | Data source health | `D` |
| Tap **More**, then **b9s version** | The release and the commit it was built from, linked on GitHub | The line under the `?` help title |
| Swipe down on the header | Hide or show the filter chips | `Ctrl-E` |
| Tap `F` | Follow live changes | `F` |

On a phone, the board stacks its columns as boxes, one below the other under the filter chips, as the direction A mockup draws it ([ADR 0052](adr/0052-responsive-native-web-redesign.md)). Each box has a header with the status, the card count and a fold control, and its cards inside, grouped into epic lanes. A tap on the header folds the box to its header, and the fold survives a reload. The Closed box comes last and starts folded. It shows under the chips a first visit starts with, Open, In prog and Blocked, and under none. A narrower chip filter hides it until the Closed chip is on. On the board the chips count cards, so a chip and its box header agree, and the ⚙ chip at the end of the row opens the board options. A lane's header shows the epic, its completion and the card count, and stays at the top while you scroll through the lane. A card nested below another task names that parent on a third line ([ADR 0022](adr/0022-make-the-phone-epic-rail-an-index.md)).

No gesture starts in the outer 24 px of the screen, because iOS and Android use the edges for back and home. The `?` button shows this table in the app.

The address shows the view and the open issue, for example `#/board/bd-12`. A reload or a shared link opens the same place. Moving the cursor or swiping to a sibling replaces the open issue rather than adding a step, so one Back closes the detail.

### Laptop, desktop and iPad

A window at least 768 px wide, the tablet, desktop and wide size classes of ADR 0052, shows the whole board at once, and the views move from the bottom bar to a rail at the left. Every column sits side by side, and each epic is a swimlane across them. As in the TUI, the board opens on the epic rail: the first column holds one cell per epic, level with its lane, with the same facts as the TUI's epic cell: the first sentence of its description, done/total and the open P0 and P1 count, the in-progress, waiting and ready counts, and its labels, owner, due date and last change. Each issue is one line with its type, ID, title and the `blocked`, `lane`, `blocks` and `P0` or `P1` tags, and a card sits indented below its parent when both are in the same cell. The selected card opens to show its meta line. Each lane has three heights, and the arrow in its epic cell or `Tab` steps through them. Compact, where every lane starts, is as tall as the epic cell and never shorter than three cards. Open grows until the Open and In progress cells show all their cards. Full is as tall as the lane's tallest cell. A cell with more cards than its lane's height shows the cards that fit, and a fade marks each edge with more cards past it. Only the cell that holds the cursor's card scrolls and shows a scroll bar, and the cursor keys scroll it to keep the selected card in view. Over any other cell the wheel scrolls the board, and a click on a card brings the cursor, and the scrolling, to its cell ([ADR 0054](adr/0054-scroll-only-the-cursors-cell-in-the-web-epic-rail.md)). `Shift-Tab` steps every lane together, and first brings lanes at different heights back to Compact. Grouped by priority, a lane has only Compact and Full ([ADR 0053](adr/0053-step-epic-rail-lanes-through-three-heights.md)). `v` switches to epic rows, a header row above each lane, and the choice stays. The detail opens as a panel on the right, below the filter chips, so the board stays in view beside it. On a tablet, upright or on its side, the list keeps a pane of 300 to 420 px at the left and the detail takes the rest, and a hardware keyboard works the split with the same keys as a desktop. `\` or the panel's ⤢ button widens it over the views, with the rail still in reach, and again makes it a panel. A phone stacks the columns as foldable boxes instead. The tests run this layout in current Chrome, Safari and Firefox.

From 1280 px, the desktop and wide classes, the rail is a sidebar with the project above the views and the connection below them, the detail is a pane beside the tree or the board rather than a panel over it, rows and cards light up under the mouse, and sheets open as a dialog in the middle of the window. A right click on a row, a card or an epic cell, or `Menu` and `Shift-F10` for the cursor row, opens a menu with the swipe actions: open, start or stop, set status, close, edit, comment, copy ID, mark, more and delete. The arrows or `j` and `k` walk it, `Enter` picks and `Esc` closes.

| Input | Effect |
|-------|--------|
| Drag a card with the mouse | Move it to the column under the pointer. The board scrolls when the pointer is near an edge |
| Right-click a row, a card or an epic cell | The context menu: open, start or stop, set status, close, edit, comment, copy ID, mark, more and delete. `Menu` or `Shift-F10` opens it for the cursor row |
| Click a column header | Fold it into a rail; click the rail to unfold it |
| Click an epic cell | Open the epic. Its arrow steps the lane's height: ▸ Compact, ▿ Open, ▾ Full |
| Click a lane header (epic rows) | Its ▾ or epic ID opens the epic; the rest of the header, title included, folds or unfolds the lane |
| Wheel or trackpad | Scroll the board. Over the epic rail's cell that holds the cursor's card, scroll that cell |
| `h` `l`, `Left` `Right` | Move the cursor to the nearest card in the previous or next column. `h` from the first column selects the lane's epic |
| `Tab`, `Shift-Tab` | Step the height of the selected card's or epic's lane, or of every lane. On epic rows they fold or unfold the lane |
| `v` | Switch between the epic rail and epic rows |
| `j` `k`, `Down` `Up` | Move the cursor through the column |
| `Ctrl-D` `PgDn`, `Ctrl-U` `Ctrl-B` `PgUp` | Move the cursor about a third of the board down or up its column |
| `Enter` | Open the detail panel. With it open, the cursor keys change the issue it shows |
| `\` | Switch the detail between a side panel and the full width |
| `z`, `Z` | Fold the cursor's column into a rail, unfold every column |
| `Esc` | Close the detail panel |

On a touch screen, a long press on a card still starts the drag.

### Keyboard

With a keyboard, the web UI takes the TUI's keys, with the same case-sensitive meaning. `?` shows the list in the app. Keys do nothing while a text field has focus, and with a sheet open only `Esc` works: it closes the sheet.

| Keys | Effect |
|------|--------|
| `j` `k`, `Down` `Up`, `PgDn` `Ctrl-B` `PgUp`, `Ctrl-D` `Ctrl-U`, `Home` `End` | Move the tree cursor, by a row, a page or half a page, or to the top or bottom |
| `PgDn` `PgUp` | Scroll a pane without a cursor by a page: a sheet, a Memory record, the detail as a phone's sheet or at full width, or the graph. Beside the list, the detail leaves them to the tree cursor |
| `h` `l`, `Tab`, `Shift-Tab`, `X` `Z` `Ctrl-A` | Collapse or expand, fold the issue, fold the whole tree, expand all, collapse all, switch |
| `p` `{` `}` | Go to the parent, the first sibling, the last sibling |
| `o` `C` `r` `a` | Show open, closed, ready or all issues |
| `/`, `n` `N`, `Ctrl-F`, `&` | Search, next or previous match, filter or find, only the matches without their ancestors |
| `f`, `x` | Show only the cursor's branch or subtree; again undoes it |
| `s`, `\|`, `v`, `F` | Sort, columns, wrap titles, follow live changes |
| `Space`, `V`, `u`, `Ctrl-\` | Mark, mark a range, unmark, clear the marks |
| `Enter` `d`, `e`, `S`, `K`, `Delete` or `Cmd-Backspace`, `c` | Open the detail, edit, status, close, delete, copy the ID and title. A Mac keyboard has no `Delete` key, and `Backspace` alone goes back |
| `Ctrl-N` | Create an issue |
| `b`, `M`, `g`, `Esc` | Board, Memory graph, dependency graph of the cursor, back |
| `t` | Open the tree pane, or switch its saved tree/list layout. A `type:` predicate keeps the list visible |
| `1`-`9`, `0`, `L` `A` `P` | Toggle a label or assignee filter, or open a project, all projects; `L` `A` `P` choose what the digits stand for |
| Fleet tab | The agent board, the context matrix, the constellation, the timeline and the project treemap, each a button in the tab's own bar. A chip opens a session's log. A public server has no fleet |
| `Ctrl-E` `H`, `D`, `Ctrl-R` `F5` | Hide the header chips, source health, reload |
| Detail: `n` `p`, `c`, `d` | Next or previous sibling, copy as Markdown, close |
| Detail: `1`-`9`, `Backspace` | Open the child with that number, instead of a project; go back to the issue before |
| Detail: `e`, `O` | Edit the issue the detail shows; open it as a read-only Markdown file in `$VISUAL` or `$EDITOR`, with any backend (the footer lists `n` `p` only in the tree and `Backspace` only after opening a child) |
| Board: `o` `i` `C`, `r`, `c` | Toggle open, in progress, closed; ready; the closed column |
| Board: `s`, `v`, `e` | Group by status, priority or type; epic rows or rail; hide empty columns |
| Board: `y`, `f`, `{` `}`, `Tab`, `Shift-Tab` | Copy the ID, show the branch, previous or next epic, step the lane's height or every lane's (epic rows and a phone fold them) |
| Board: `Ctrl-D` `PgDn`, `Ctrl-U` `Ctrl-B` `PgUp` | Move the cursor about a third of the board down or up its column |

The browser keeps a few keys, so the web UI does not use them. `Ctrl-C` copies instead of quitting, and `Ctrl-W` closes the tab. `\` `<` `>` lay out TUI panes, which the web UI does not have. Chrome on Windows and Linux takes `Ctrl-N` for a new window: use the `+` button there.

### Writes

Every write is the same `bd` command the TUI runs, in the project's checkout, as the server's `bd` actor. The row changes at once and a toast shows the command. When `bd` fails, the toast shows its error and the row goes back. A close, a status change and a card move have Undo for 5 seconds. More → Write log lists every command this browser sent.

## Mouse and tmux

The mouse wheel moves through issues and scrolls the detail pane. Because b9s captures the mouse for this, a drag does not select text, and in tmux with `mouse on` the drag goes to b9s instead of starting copy mode.

Type `:mouse` to hand the mouse to the terminal, so a drag selects text. Type `:mouse` again to scroll with the wheel. The choice is saved as `ui.mouse` in `config.yaml` and applies on the next start. Set `ui.mouse: false` to start with terminal text selection. The default is `true`, for wheel scrolling. Without it, hold the terminal's override key while you drag: `Option` in iTerm2, `Shift` in most other terminals. See [ADR 0003](adr/0003-capture-mouse-wheel-with-shift-selection.md).

A tmux binding that opens b9s with a query in a new window:

```tmux
bind-key B new-window -c '#{pane_current_path}' "b9s --filter 'status:open label:backend'"
```

## Command-line options

| Option | Effect |
|--------|--------|
| `--filter '<query>'` | Start with a [query](#search) applied |
| `--repo <prefix>` | Show only issues whose ID starts with the prefix, for example `api` |
| `--no-fallback` | Exit with status 1 when the current folder cannot be opened |
| `--debug` | Write a debug log to `.b9s/debug.log` |
| `--cpu-profile <file>` | Write a CPU profile |
| `--background-mode`, `--no-background-mode` | Turn the experimental background loader on or off for this run |
| `--check-update` | Report whether a newer release exists |
| `--update` | Install the latest release after verifying its checksum and its build provenance ([ADR 0028](adr/0028-verify-release-provenance-in-the-updater.md)); `--yes` skips the prompt |
| `--rollback` | Go back to the version before the last update |
| `--version` | Print the version and the GitHub link of the commit it was built from |
| `--help` | List the options |
| `web [options]` | Serve the project to a browser, see [Phone and browser](#phone-and-browser) |
| `ctl [--pane %N] branch [--if-known] <id>...` | Steer a running b9s, see [Steering b9s from another program](#steering-b9s-from-another-program) |
| `attach <issue-id> <file>...` | Attach files to an issue, see [Attachments](#attachments) |
| `memories [--project <dir>] [--id <id>] [--print]` | Browse or print Memories, see [Memory Beads preview](#memory-beads-preview) |

The background loader moves file reading off the UI thread. It is off by default. The flags win over `B9S_BACKGROUND_MODE=1` or `0` in the environment, which wins over `experimental.background_mode: true` in the configuration file.

## Updating b9s

`b9s --version` names the build. A release prints `b9s v1.3.3 (0704a347)`. A build from an untagged commit, such as `make build` or `go install`, prints `dev after v1.3.2 (0704a347, modified)`: the nearest earlier tag, and `modified` when the tree had uncommitted changes. The `?` help overlay and the web app's **More** tab show the same build, with the commit linked to GitHub.

`b9s --check-update` compares the running version with the latest GitHub release, and `:update` in the tree opens the same check as a confirmation. `b9s --update` downloads that release, verifies its checksum and its build provenance ([ADR 0028](adr/0028-verify-release-provenance-in-the-updater.md)), keeps the current binary as `<binary>.backup` and replaces it. `b9s --rollback` restores the backup. With Homebrew, `brew upgrade b9s` does the same job. A `.deb` or `.rpm` install is upgraded with the next release's package (`dpkg -i` or `rpm -U`), not with `b9s --update`, which would replace a file the package manager owns.

For a macOS app bundle, download the new DMG from the [latest release](https://github.com/vanderheijden86/b9s/releases/latest). `b9s --update` refuses to replace a binary inside an `.app` bundle because that would break its code signature. This also applies when `/usr/local/bin/b9s` is a symlink to the bundled binary.
