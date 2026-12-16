# fe

A minimal, modal terminal file explorer in Go, using
[Bubble Tea](https://github.com/charmbracelet/bubbletea) and
[Lip Gloss](https://github.com/charmbracelet/lipgloss), themed Tokyo Night.
You navigate two side-by-side panes with `hjkl`, run file actions with single
keys, and press `/` to filter.

Because it owns its own input loop, real vim motions work: `gg` / `G`, `g`-chords
that jump straight to a directory, visual selection with `V`.

It can also stand in for the **desktop file dialog**: when a browser or other
app asks you to pick a file to upload or a place to save a download, `fe`
opens instead of the GTK/KDE dialog. See
[fe as your file dialog](#fe-as-your-file-dialog).

> **Note:** this is a normal binary, so it does **not** change your shell's
> directory on quit. It's for browsing and file operations.

> **Note:** `fe` is **vibe-coded** — nearly every line was written by an LLM
> from prompts, not typed by hand. It has tests and daily use behind it, but it
> also deletes files with no undo. See
> [How this was built](#how-this-was-built).

## Install

`fe` is a Linux program — it leans on `lsblk`, `udisksctl`, `/proc` and
`xdg-open` throughout. Prebuilt binaries are published for **x86-64** and
**arm64**; they are statically linked, so they need no runtime libraries at all.

### One-liner

```bash
curl -fsSL https://raw.githubusercontent.com/klemengit/file_explorer/main/install.sh | bash
```

or with wget:

```bash
wget -qO- https://raw.githubusercontent.com/klemengit/file_explorer/main/install.sh | bash
```

This downloads the latest release for your architecture, checks it against the
published `SHA256SUMS`, and installs it to `~/.local/bin/fe`. **No Go needed.**

| Variable | Effect |
|---|---|
| `FE_VERSION=v0.1.0` | install a specific release instead of the latest |
| `FE_BIN_DIR=/usr/local/bin` | install somewhere other than `~/.local/bin` |

Or grab a binary yourself from the
[releases page](https://github.com/klemengit/file_explorer/releases) and drop it
on your `PATH`.

### Building from source

Needs Go ≥ 1.24.2. Use this for your own edits, or on an architecture the
releases don't cover.

```bash
git clone https://github.com/klemengit/file_explorer.git
cd file_explorer
./build.sh
```

`build.sh` checks for Go, builds `fe-tui/`, stamps the version from `git
describe`, and installs the binary. It honours `FE_BIN_DIR` too, and run
straight from a pipe it clones into a temp directory first.

By hand it's just:

```bash
cd fe-tui
go build -o fe .                 # produces the self-contained ./fe binary
install -m755 fe ~/.local/bin/fe # put it on your PATH
```

After editing the source (for example adding apps to `curatedApps` in
`openwith.go`), just re-run those two commands to rebuild and reinstall.

### Optional external tools

`nvim` (edit), `xdg-open` (open files / open dir in file manager), `zip` /
`unzip`, plus `lsblk` and `udisksctl` for the `M` drives window, and `zoxide`
for the `Z` jump list. The `O`
open-with menu picks up any of a broad set of apps found on your `PATH`.

## Usage

```bash
fe            # browse the current directory
fe ~/code     # browse a specific directory
fe -1         # start with one pane instead of two (also --single)
fe --version  # which build is this

# as a file dialog: write the chosen path(s) to OUT and quit
fe --choose OUT [--multiple] [--directory] [--save NAME] [directory]
```

Each row shows the name plus a size and last-modified date (`YYYY-MM-DD HH:MM`);
directories and symlinks show `-` for size. The columns hide automatically on
very narrow terminals.

## Keybindings

| Key                | Action                                   |
|--------------------|------------------------------------------|
| `h` / `←`          | parent directory                         |
| `j` / `↓`          | down                                     |
| `k` / `↑`          | up                                       |
| `l` / `→` / `enter`| enter directory / open file              |
| `gg`               | go to top                                |
| `g` + key          | go to a directory — `gd` Downloads, `gh` home, … |
| `ctrl-l`           | go to a typed path (`tab` completes)     |
| `G`                | go to bottom                             |
| `ctrl-d` / `ctrl-u`| half page down / up                      |
| `w`                | one pane / two panes                     |
| `V`                | visual select (`j`/`k` extend, `V` keeps)|
| `space`            | select / deselect, then move down        |
| `esc`              | leave visual mode / clear the selection  |
| `o`                | open in the default app (`xdg-open`)     |
| `O`                | open with… (searchable app menu)         |
| `e`                | edit in `nvim`                           |
| `E`                | reveal in the system file manager (selected in its folder) |
| `J`                | open in `just-doc` (PDF, Markdown, HTML) |
| `y`                | yank (copy)                              |
| `x`                | cut                                      |
| `p`                | paste here                               |
| `c`                | copy path / name to clipboard (menu: `a`/`r`/`n`/`d`) |
| `d`                | delete (confirms; no trash, no undo)     |
| `r`                | rename                                   |
| `a`                | new file — or folder, if the name ends `/`|
| `z`                | zip / unzip                              |
| `/`                | filter (`enter` opens, `esc` keeps it)   |
| `ctrl-r`           | reload both panes                        |
| `t`                | sort by name / newest                    |
| `.`                | show / hide dotfiles                     |
| `D`                | show / hide directories                  |
| `f`                | deep find (recursive)                    |
| `n`                | cycle sort: newest → oldest → name        |
| `m`                | bookmark current directory               |
| `b`                | jump to a bookmark (`ctrl-d` deletes)    |
| `Z`                | jump to a zoxide directory (`ctrl-d` forgets) |
| `M`                | external drives (mount / unmount / eject)|
| `s`                | properties — size of a directory, and what is in it |
| `:`                | command palette — search every command    |
| `?`                | toggle help                              |
| `q` / `ctrl-c`     | quit                                     |

In the filter and picker menus: type to narrow, `↑`/`↓` (or `ctrl-j`/`ctrl-k`)
to move, `enter` to select. `esc` cancels a picker, but in the filter it keeps
the match — see [Prompts](#prompts--r-a-z-d). Both are floating windows.

Every one of these commands lives in a single list in the source, which the key
dispatch, the `?` help and the `:` palette all read. There is no second copy to
keep in step, so a command cannot be bound but undocumented.

### The command palette (`:`)

`:` opens a floating window listing every command with the key that runs it.
Type to narrow it, `↑`/`↓` to move, `enter` to run, `esc` to close.

```
╭────────────────────────────────────────╮
│ commands                               │
│ › zip                                  │
│ ▶ zip / unzip                         z│
│ ↑↓ move · enter run · esc close        │
╰────────────────────────────────────────╯
```

It is for **finding** commands, not for running them quickly — every command in
it is already one keypress away, and the palette shows you which keypress, so
using it teaches you not to need it. That is also why it matches on words the
row doesn't show: `mkdir` finds "new file", `archive` finds "zip / unzip".

The plain motions (`j`, `k`, `ctrl-d`, `space`, …) are left out — a fuzzy list
is a slow way to press `j` — but they are still in `?`.

A command that can't do anything right now (`paste` with nothing yanked) stays
in the list, greyed out, so the palette answers "can `fe` do this at all?" as
well as "do it". Picking one says why instead of doing nothing.

It is **not** a command line: there is nothing to type arguments into, because
the prompt windows already collect those.

### Go-to chords (`g`)

`g` waits for a second key and jumps the active pane straight there — `gd` for
Downloads, `gh` for home. It's the same chord `gg` already used, extended: the
key after `g` is always taken as part of the chord, so `gd` can never be read as
`d` (delete).

While the `g` is pending the footer lists what the next key will do, so nothing
has to be memorised; `esc` (or any unbound key) calls it off. Hesitate about
0.4 s and the full list floats up as a window — see
[Which-key](#which-key-windows). The same list is in the `?` help.

| Chord | Goes to |
|-------|---------|
| `gg`  | the top of the list (as before) |
| `gh`  | your home directory |
| `gd`  | Downloads |
| `gD`  | Documents |
| `gk`  | Desktop |
| `gp`  | Pictures |
| `gm`  | Music |
| `gv`  | Videos |
| `gc`  | `~/.config` |
| `gt`  | `/tmp` |
| `gr`  | `/` |
| `g.`  | the directory `fe` was started in |
| `go`  | whatever the **o**ther pane is showing |

The user directories come from your desktop's own XDG settings rather than from
hardcoded English names, so on a localized system `gd` goes to `~/Prenosi` and
says so. **A chord whose directory doesn't exist is dropped**, and so is one
that would only repeat an earlier chord — a machine with no `~/Music` simply has
no `gm`, and one whose Desktop is configured as the home directory has no `gk`.
Press `?` to see what your machine ended up with.

#### Your own chords

Put them in `${XDG_CONFIG_HOME:-~/.config}/fe/goto`, one per line — a
single-character key, then the directory:

```
# key  where it goes
w      ~/work/current
n      ~/notes
d  =   /mnt/big/downloads     # replaces the built-in gd
```

`~` is expanded, `#` starts a comment, and an `=` between the two is optional.
A key that already exists is replaced where it stands; anything else is added
after the built-ins. `gg` is the one chord that can't be rebound.

### Typing a path (`ctrl-l`)

`ctrl-l` opens a window to type or paste a path into, and `enter` goes there. A
file's path goes to its folder with the cursor on the file. `~` works, a path
without a leading `/` counts from the current directory, and a pasted `file://`
link or quoted path is understood. `tab` completes names and lists the matches
when there are several. A path that doesn't exist keeps the window open, so you
can correct it.

### Where the panes start

The **left** pane always opens in the directory `fe` was invoked from (or the
one given on the command line). The **right** pane picks up wherever it was when
you last quit, so the place you were copying to is still there next time.

That one path is written on exit to
`${XDG_STATE_HOME:-~/.local/state}/fe/right-pane`. If it has since been deleted
— an unplugged drive, say — the right pane just opens alongside the left one.
Delete the file to forget it.

### One pane (`w`, `-1`)

`w` hides the pane you are not in and gives the one you are in the full width;
`w` again brings the other back, still in the directory you left it in. While
there is only one pane, `tab` and `F5` / `F6` do nothing. To start that way,
run `fe -1` (or `fe --single`) — a shell alias makes it the default.

### Keeping up with the directory (`ctrl-r`)

A pane notices files that appear or disappear underneath it — finish a download
into the directory you are looking at and the entry shows up on its own. There
is no filesystem watch behind this: once a second each pane checks its own
directory's modification time and re-reads it only when that has moved, which
costs two `stat` calls a second while `fe` sits idle. Switching panes with `tab`
re-reads both, and `ctrl-r` does it on demand.

A directory's modification time does not move when a file already inside it is
written to, so a download filling up would otherwise keep the size it had when
it started. Every fifth check reads regardless, which keeps the size and date
columns honest within a few seconds.

The cursor stays on the **entry** it was on, not the row number — a new file
sorting in above it does not drag your selection down a line. A pane holding a
live visual range is left alone until you commit or cancel it, and so is the
listing under an open prompt or confirmation, which is still naming the files it
was opened on.

### Floating windows

The menus are small windows that float in the middle of the screen with both
panes still visible around them, rather than pages that take the screen over:
`?` (help), `:` (command palette), `O` (open with), `c` (copy to clipboard),
`b` (bookmarks), `s` (properties) and `M` (drives). Each one sizes itself to
its contents and to your terminal.

The one exception is `f` (deep find), which stays full-screen: it lists every
file under the current directory, so it wants all the room it can get.

#### Which-key windows

A chord — a key that waits for a second key, of which `g` is currently the only
one — floats up a window naming everything the next key can do:

```
╭──────────────────────────────╮
│ g — goto                     │
│ g  top         v  Videos     │
│ h  ~           c  .config    │
│ d  Downloads   t  tmp        │
│ D  Documents   r  /          │
│ p  Pictures    .  start dir  │
│ m  Music       o  other pane │
│ esc cancel                   │
╰──────────────────────────────╯
```

**It waits about 0.4 s first.** Type `gd` at speed and no window ever appears —
you already knew the key. Pause, and the window arrives to tell you. A window
that opened instantly would flash on every chord you know by heart, which is
the reason vim's which-key makes the same bargain.

Nothing in this is specific to `g`: a new chord prefix is one entry in the
source's chord list, and its hint line, its window and its `?` entries all come
out of that entry.

#### Prompts (`/`, `r`, `a`, `z`, `d`)

Every prompt is a floating window too — the way `:` works in Neovim, or an
input in yazi — rather than a line squeezed into the footer. Each one is
titled with what it is doing, says what it is acting on, and lists its own
keys along the bottom:

```
╭────────────────────────────────────────────────╮
│ rename                                         │
│ renaming 'plain.md'                            │
│ › plain.md                                     │
│ enter confirm · esc cancel                     │
╰────────────────────────────────────────────────╯
```

The panes keep updating underneath, which is what makes the filter usable:
type in the `/` window and the active pane narrows to the matches behind it as
you go. `↑`/`↓` (or `ctrl-j`/`ctrl-k`) move through them without leaving the
window.

The two ways out differ in what they do with the match, not in whether they
keep it. `enter` acts on it — a directory is entered, a file opened. `esc`
closes the window and leaves the cursor sitting on it in the restored list, so
the next key can be `r`, `d`, `y` or anything else that works on one entry. The
filter is a lens over the pane you are already standing in, so putting the lens
away should not move you. A filter that matched nothing has nothing to keep, and
`esc` returns the cursor to the row it opened on.

The `d` delete confirmation is a window on the same footing — `y` or `enter` to
go ahead, `n` or `esc` to back out.

A long directory path in the window's second line is cut from the **left**
(`…/file_exp/fe-tui`), since the tail is the part that tells you where you are.

The help window lays the bindings out in two columns when the terminal is wide
enough and falls back to one column when it isn't; if the list still doesn't
fit, `j`/`k` (and `ctrl-d`/`ctrl-u`, `g`/`G`) scroll it.

### Creating files and folders (`a`)

`a` asks for a name and makes it in the active pane's directory. One prompt
covers both cases: a plain name gives you an empty **file**, and a name ending
in `/` gives you a **folder**.

```
a  →  report.md           an empty file
a  →  drafts/             a directory
a  →  drafts/v2/notes.md  the file, plus any parent directories it needs
```

Missing parent directories are created along the way, so you can type a whole
path in one go. The cursor then lands on the new entry's first component
(`drafts` in the last example), which is the part actually visible here.

Names have to stay inside the directory you're in: absolute paths and names
that climb out with `..` are refused, as is a name that already exists — `a`
never overwrites anything.

### Multi-selection (`V`, `space`)

Two vim-flavoured ways to select several entries at once:

- **`V`** starts a linewise visual selection at the cursor. `j`/`k` (and every
  other motion) extend or shrink it live. A second `V` keeps the range as a
  selection; `esc` throws it away.
- **`space`** toggles the entry under the cursor and steps down one row, so you
  can tap it repeatedly to pick out a block.

Selected rows are green and carry a `*` in the gutter next to the cursor arrow;
the pane header shows `[2 selected]`, and `[VISUAL]` while a range is live.
Pressing `esc` with no live range clears the selection.

Every action that can sensibly work on more than one entry acts on the whole
selection: `y` / `x` / `p` (yank, cut, paste), `d` (delete — one confirmation
for the batch), `F5` / `F6` (copy / move to the other pane), `z` (zip),
`c` (copy paths to the clipboard, one per line), `e` (open all in `nvim`),
`o` (open each in its default app) and `O` (open with…). With nothing selected they act on the row under the cursor
exactly as before, so nothing changes when you don't use the feature.

The action **consumes** the selection: once it has run, the marks are cleared
(a partially failed run keeps whatever it didn't get to). The selection is also
per-directory — it is dropped when the pane navigates elsewhere — and marks
hidden by an active filter are left out, so a bulk action never touches
something you can't see.

`..` can never be selected.

### Zipping several entries (`z`)

With one entry selected (or none), `z` behaves as before: it zips
`foo` → `foo.zip`, or unzips a `.zip`. With several entries selected it asks for
an archive name — prefilled with the current directory's name — and packs them
all into that one archive.

### Open (`o`, `O`)

`o` hands the highlighted entry straight to `xdg-open` — whatever your desktop
has registered for it. A file opens in its default application; a directory
opens in your file manager, so `o` on a folder is `E` for the row under the
cursor. With several entries selected it opens each one in turn. Nothing is
asked and the listing stays where it is.

`l` / `enter` also opens a file with `xdg-open`, but on a directory it walks
into it instead — that's the difference.

`O` opens a searchable menu of applications for the highlighted file, rather
than a bare command prompt. The list is a curated set of common apps (editors,
browsers, image / media / PDF viewers, office suites, file managers) filtered
down to those actually found on your `PATH`, so you only see apps you have. Type
to fuzzy-filter, `enter` to launch.

- **Terminal apps** (`nvim`, `less`, `ranger`, …) take over the screen and the
  listing reloads when they exit.
- **GUI apps** (VS Code, Firefox, GIMP, …) launch detached in the background.
- **`Default app (xdg-open)`** sits at the top; **`Custom command…`** sits at
  the bottom and drops into a free-form command prompt (the old `O` behaviour).

To add or reorder entries, edit the `curatedApps` list in `openwith.go`.

### Properties, and the size of a directory (`s`)

A directory's size, as the listing shows it, is a dash. The number the
filesystem keeps is the size of the entry list, not of what is inside — so the
listing does not pretend to know.

`s` goes and finds out. It opens a small window over the panes with what the
entry is, when it changed, who owns it and what it is made of:

```
╭──────────────────────────────────────────────────────╮
│ properties                                           │
│ file_explorer                                        │
│ ~/code/file_explorer                                 │
│                                                      │
│ type      directory                                  │
│ size      6.8M  (7,113,544 bytes)                    │
│ contents  47 files · 3 directories                   │
│ modified  2026-09-17 07:11                           │
│ mode      drwxrwxr-x  klemen:klemen                  │
│                                                      │
│ largest inside                                       │
│    6.5M  fe-tui/                                     │
│   27.0K  README.md                                   │
│    1.4K  build.sh                                    │
│ esc close                                            │
╰──────────────────────────────────────────────────────╯
```

For a directory that means walking the whole tree, which takes as long as it
takes. The walk runs in the background and the window counts up while it goes —
the size reads `1.2G so far…` until it is done — so a big tree tells you
something immediately instead of freezing `fe`. `esc` closes the window and
calls the walk off.

**largest inside** is the point of the whole thing: every byte is charged to the
entry directly inside this directory that it sits under, so the list answers
"where did the space actually go" without descending anywhere. It is dropped on
a terminal too short to hold it — the numbers matter more than the list.

Some details worth knowing:

- Sitting on `..` gives you the properties of the directory you are in, which is
  how you size the current directory rather than one below it.
- Dotfiles are counted whether or not the pane is showing them. A `.git` takes
  up the same room either way, and is usually the answer.
- Symlinks are counted at their own size and never followed, so a link pointing
  back up the tree can't send the walk round in circles, and a link out of it
  can't charge this directory for bytes that live elsewhere.
- Anything unreadable is counted and stepped over. When that happens the window
  says how many entries it could not read, and the total reads `at least …`.
- This is apparent size, the same thing `du --apparent-size` reports: the sum of
  what the files say they are. Actual disk usage differs — block rounding makes
  it larger, sparse files and compression make it smaller.

### External drives (`M`)

`M` opens a small window floating over the two panes that lists your external
drives — USB sticks, SD cards, external disks: anything `lsblk` reports as
removable or hotplug. Internal partitions and your root filesystem are
deliberately left out, so there is no way to eject the disk you are running on.

Each row shows the drive's label (falling back to its vendor and model), its
size, its filesystem and where it is mounted; the line underneath gives the
device node and how much space is free.

This window is modal: only its own keys do anything, so the browse commands
(`y`, `p`, `d`, `z`, …) stay inert while it is open.

| Key             | Action                                              |
|-----------------|-----------------------------------------------------|
| `j` / `k`       | move                                                |
| `enter` / `l`   | open the drive in the active pane, mounting it first if needed |
| `u`             | unmount                                             |
| `e`             | eject — unmount, then power the device off          |
| `r`             | re-read the drive list                              |
| `F`             | force unmount — only offered after a "busy" failure |
| `esc` / `q`     | close                                               |

Unmounted drives are listed too: `enter` mounts them (via `udisksctl`, which
needs no root) and jumps straight in. `u` just unmounts; `e` additionally powers
the device down so it is safe to unplug — and if the hardware refuses the
power-off, the status line says the drive was only unmounted rather than
claiming otherwise.

Mount and eject run in the background, so the window stays drawn and reports
`Ejecting …` while it works; keys are ignored until it finishes. If a pane was
browsing inside a drive you just unmounted, that pane falls back to your home
directory instead of showing a directory that no longer exists.

Requires `lsblk` (util-linux, present on any Linux) for the listing, and
`udisksctl` (udisks2) for mounting and powering off; `umount` and `eject` are
used as fallbacks where they can stand in.

#### When the drive is busy

A drive won't unmount while something still has a file open on it, and the
error the system gives back is famously unhelpful:

```
Error unmounting /dev/sda1: GDBus.Error:org.freedesktop.UDisks2.Error.DeviceBusy: …
```

`fe` cuts that down to the part that matters and then answers the obvious next
question — *what* is holding it — by listing the offending processes with their
PID, name, and the file or directory each one has open:

```
 USB DISK is busy — 2 processes are using it
   12345  nvim            /notes.md
     999  bash            /
```

Paths are shown relative to the drive, so it's usually clear at a glance which
window to go and close. Do that, press `r` to re-check, and the unmount will go
through.

The list is gathered from `/proc`, so it needs no extra tools — but for the
same reason it only sees your own processes. If nothing can be identified the
window says so ("something still has it open") rather than pretending the drive
is free.

If you'd rather not hunt down the process, `F` forces a **lazy unmount**: the
filesystem is detached immediately and cleaned up once the last process lets
go. This is offered only after a busy failure, and only on its own key, because
anything not yet written to the drive can be lost. Closing the program properly
is always the safer route.

One thing `fe` handles on your behalf: if `fe` itself was started from inside
the drive, its own working directory would pin the mount, so it steps back to
your home directory before unmounting.

### Copy to clipboard (`c`)

`c` opens a small menu of things to copy to the **system clipboard** for the
highlighted entry: its **absolute path** (`a`), its **relative path** (`r`,
relative to the directory `fe` was launched from), its **file name** (`n`), or
its **directory** (`d`). Each row previews the exact text and prints its key, so
`c d` copies the directory outright; `↑↓` and `enter` work too. There's no
filter to type into — any other key is ignored, and `esc` closes the menu.

With several entries selected each row copies the whole list — one path (or
name) per line — and the menu previews them joined with `·`.

This uses the system clipboard (via `wl-copy` / `xclip` / `xsel`), unlike the
in-memory `y`/`x`/`p` yank-and-paste — so you can paste the path into other
programs.

### Bookmarks (`m`, `b`)

`m` bookmarks the active pane's directory; `b` opens a picker of saved
bookmarks (`enter` jumps to one, `ctrl-d` deletes the highlighted one). Stale
bookmarks — directories that have since been deleted — are reported when you try
to jump to them. They are stored one path per line in
`${XDG_DATA_HOME:-~/.local/share}/fe/bookmarks`.

### Zoxide jumps (`Z`)

If you use [zoxide](https://github.com/ajeetdsouza/zoxide), `Z` opens a floating
picker of the directories it knows, best-frecency first — the same list `zi`
would give you, in fe's own window instead of `fzf`. Type to narrow, `enter`
jumps the active pane there.

```
╭──────────────────────────────────────────────────────╮
│ zoxide  ·  enter: go · ctrl-d: forget                │
│ / git                                                │
│ ▶ ~/Data/git_repos                                   │
│   ~/Data/git_repos/file_exp/.git                     │
│ type to filter · ↑↓ move · enter select · ctrl-d …   │
╰──────────────────────────────────────────────────────╯
```

**fe only reads the database — it never adds to it.** Browsing around in fe
does not quietly reorder the list your shell has built up, so `Z` reaches
exactly the places you actually went to, and nothing else. The one exception is
one you ask for: `ctrl-d` runs `zoxide remove` on the highlighted entry. That
forgets the directory; it does not delete it.

Typing narrows the list by **zoxide's** rule rather than fe's ordinary fuzzy
match: the terms have to appear in the path in order, and the last one has to
land in the final path component. So `git` offers `~/Data/git_repos` but not
the dozen projects living underneath it — which is what `z git` already does in
your shell, and the reason the list stays short enough to read.

Directories in the database that no longer exist are left out. Unlike a
bookmark — a list you curate by hand, where a dead entry is worth a complaint —
a zoxide database collects them as a matter of course, so reporting them would
be noise.

Without zoxide installed, `Z` and its palette entry stay listed but greyed out,
and say `zoxide is not installed` rather than doing nothing.

## fe as your file dialog

On Linux, browsers and most desktop apps don't draw their own open/save
dialog. They ask **xdg-desktop-portal** (a background service that provides
desktop dialogs to apps), which hands the job to a **backend** — normally the
GTK or KDE file chooser. The
[termfilechooser](https://github.com/hunkyburrito/xdg-desktop-portal-termfilechooser)
backend runs a terminal program instead, and `fe --choose` is built to be that
program.

### What it looks like

The dialog is `fe` with one pane — the second one is there to copy and move
between, which a dialog never does — and a footer saying what was asked for:

| Dialog | Keys |
|---|---|
| Open a file | `enter` on a file chooses it; `enter` on a folder goes in |
| Open several files | `space` / `V` to select, then `enter` |
| Choose a folder | go into it, then `enter` on the first line, "choose this folder" |
| Save | go to the folder, `enter` on the first line, "save here as …", then confirm or edit the name; `enter` on an existing file replaces it (after asking) |
| Any | `ctrl-l` and a path: a folder is opened, a file is chosen, a new name is saved as |
| Any | `q` / `ctrl-c` cancels |

The cursor starts on that first line in every folder you go into, so saving is
`enter` twice. `ctrl-s` does the same from any line.

Everything else still works — `/` filter, `f` deep find, `b` bookmarks, `g`
chords, `Z` zoxide, and `a` to make a new folder before saving into it.

On its own, `fe --choose OUT` writes the chosen paths to `OUT`, one per line,
and leaves `OUT` empty when cancelled. `--multiple`, `--directory` and
`--save NAME` select the kind of dialog. That contract is all the portal
needs; the rest is wiring.

### Setting it up

1. **Install the backend.** On Arch: `yay -S xdg-desktop-portal-termfilechooser`
   (the hunkyburrito fork). Elsewhere, see its README.

2. **Install the wrapper.** [`fe-chooser.sh`](fe-chooser.sh) translates the
   portal's arguments into `fe --choose …` and runs it in a terminal:

   ```bash
   mkdir -p ~/.config/xdg-desktop-portal-termfilechooser
   install -m755 fe-chooser.sh ~/.config/xdg-desktop-portal-termfilechooser/
   ```

3. **Point the backend at it** — `~/.config/xdg-desktop-portal-termfilechooser/config`:

   ```ini
   [filechooser]
   cmd=/home/YOU/.config/xdg-desktop-portal-termfilechooser/fe-chooser.sh
   default_dir=/home/YOU/Downloads
   open_mode=suggested
   save_mode=last
   ; fe's save prompt does the job of the placeholder file the portal
   ; would otherwise create, and that file would make every save ask to replace
   create_help_file=0
   ; the terminal fe runs in; without this line the portal uses kitty
   env=TERMCMD=xdg-terminal-exec --app-id=fe-chooser --title=fe --
   ```

   `xdg-terminal-exec` opens your default terminal; name one directly if you
   prefer (`foot --app-id=fe-chooser`, `kitty --class fe-chooser`, …). The
   terminal must stay open until `fe` exits — a launcher that hands the
   window to an already-running terminal and returns at once won't work.

4. **Make the portal use it for file dialogs only** —
   `~/.config/xdg-desktop-portal/<desktop>-portals.conf`, e.g.
   `hyprland-portals.conf` or `sway-portals.conf`. Keep your existing
   `default=` line; add the `FileChooser` one:

   ```ini
   [preferred]
   default=hyprland;gtk
   org.freedesktop.impl.portal.FileChooser=termfilechooser
   ```

5. **Restart the portal**, then the browser:

   ```bash
   systemctl --user restart xdg-desktop-portal-termfilechooser xdg-desktop-portal
   ```

6. **Optional: float the window.** The `TERMCMD` above gives the terminal
   the app-id `fe-chooser`, so a window rule can make it look like a dialog. For
   Hyprland (Lua config, e.g. Omarchy):

   ```lua
   o.window("^fe-chooser$", { float = true, center = true, size = { 1100, 700 } })
   ```

To go back to the usual dialog, delete the `FileChooser` line from step 4 and
restart the portal.

Chromium-based browsers (Chrome, Brave, Chromium) and Firefox use the portal
when it is there; Firefox may need `widget.use-xdg-desktop-portal.file-picker`
set to `1` in `about:config`. If something doesn't open, run the wrapper by
hand — `./fe-chooser.sh 0 0 0 ~ /tmp/out 1` should open `fe` and, after you
choose, leave the path in `/tmp/out`. The portal logs to the user journal:
`journalctl --user -u xdg-desktop-portal-termfilechooser` (status 127 there
means the terminal command was not found).

## Odds and ends

- The clipboard behind `y` / `x` / `p` is **in-memory**, so it lasts one session;
  the pending item shows in the status line.
- Deep find (`f`) is implemented natively in Go — no `fd` or `find` dependency.
- `n` cycles the current directory's ordering: **newest first → oldest first →
  original (name) order**, a flat `ls -t`-style sort over the current directory.
  The header shows `[newest]` or `[oldest]` while a time sort is active.

## Where things live

| Path | What |
|---|---|
| `${XDG_DATA_HOME:-~/.local/share}/fe/bookmarks` | bookmarks, one path per line |
| `${XDG_CONFIG_HOME:-~/.config}/fe/goto` | your own `g` chords |
| `${XDG_STATE_HOME:-~/.local/state}/fe/right-pane` | the right pane's last directory |

## Theme

Colors are the Tokyo Night palette in `fe-tui/theme.go`. Edit those to retheme.

## How this was built

`fe` is vibe-coded. Nearly every line of Go was written by an LLM from prompts
describing the behaviour wanted, rather than typed by hand. What each key does,
what to reject, and when to say "no, that reads badly" is human. The
implementation mostly is not.

That belongs in the README rather than being left for you to guess, because of
what this program does. `fe` deletes, moves and overwrites files. `d` is
`os.RemoveAll` — it does **not** go to a trash folder, and there is no undo. A
file manager that gets an edge case wrong costs you data rather than a stack
trace, and code written this way is not trustworthy merely because it compiles
and reads fluently. Reading fluently is the thing an LLM is best at.

What there is to lean on:

- **180 tests** over roughly 6,400 lines of Go — `cd fe-tui && go test ./...`.
  They cover the destructive paths (bulk delete, yank and paste between panes)
  alongside rendering and key dispatch, but they are nowhere near exhaustive.
- Everything destructive asks first. `d` says how many entries it is about to
  remove, and paste asks before overwriting anything already there.
- Daily use on one machine, which catches everyday bugs and nothing rare.
- No security review, no audit, one pair of eyes.

Treat it like any small tool from a stranger's GitHub: fine for your own files,
worth a backup before you point it at something you cannot lose. It is about
10,600 lines including tests — small enough to read yourself, if that matters.
