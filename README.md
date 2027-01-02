# inks

A fast, keyboard-driven text editor for code and prose. inks is a native macOS app written in Go. It draws its own UI with [Gio](https://gioui.org), so there's no web view; the app is about 18 MB.

## Install

Download `inks_<version>_arm64.dmg` from the [releases](https://github.com/inkstom/inks/releases), open it and drag **inks** to Applications.

Releases are signed with a Developer ID and notarized by Apple, so inks opens like any other app. It runs on macOS 13 or later.

A copy you build yourself (or a release from before notarization) is signed ad hoc, so its first launch is blocked. Right-click inks in Applications and choose **Open**, or allow it in **System Settings › Privacy & Security**. To skip the check for a copy you built or trust:

```bash
xattr -dr com.apple.quarantine /Applications/inks.app
```

### Updates

inks checks GitHub for a newer release about 10 seconds after launch and then once a day. When there is one, the status bar says so (`inks 1.5.0 available`); click it to **Install and Relaunch**, read the **Release Notes**, or **Skip This Version**. **inks › Check for Updates…** (also in the Command Palette) checks right away.

Installing downloads the disk image for your Mac to `~/Library/Caches/inks/Updates`, checks it against the release's `SHA256SUMS`, verifies the new app's code signature (and, once releases are signed with a Developer ID, that the signing team matches and Gatekeeper accepts it), then swaps it in place of the running `inks.app` in one step and reopens inks with your windows and unsaved changes. If inks can't write to the folder it's in, it opens the disk image in Finder for you to drag over instead. The `inks` command keeps working, since it links into the bundle.

inks never installs an older version or a pre-release, and the check sends nothing but the request itself. `"update_check": false` in Settings turns the automatic checks off.

### The `inks` command

Like VS Code's `code`, the `inks` command opens files and folders from a terminal. Install it with **Tools › Install 'inks' Command in PATH**. This links `/usr/local/bin/inks`, or `/opt/homebrew/bin/inks` when only that one is writable, and asks for an administrator password only if neither is. The **Shell Command** entries in the Command Palette install or uninstall it.

```bash
inks                    # this folder in a window (or the window already showing it)
inks ~/code/site        # a folder: its own window
inks main.go notes.md   # files: the window whose folder holds them, else the active one
inks -g main.go:42:7    # open at line 42, column 7
git log | inks -        # read standard input into a new tab
```

| Option | What it does |
| --- | --- |
| `-n`, `--new-window` | Open in a new window |
| `-a`, `--add` | Add the folders to the active window |
| `-g`, `--goto` | Paths may end in `:line` or `:line:column` |
| `-w`, `--wait` | Return once the files are closed (for `git config --global core.editor "inks -w"`) |

inks starts if it isn't running. A file that doesn't exist yet opens as a new tab and is created when you save it. For a build from source, link `bin/inks` onto your PATH yourself.

## Build from source

Requires macOS 13 or later, Go 1.27+, and the Xcode Command Line Tools (`xcode-select --install`). Python 3 is only needed for plugins.

```bash
make            # build/inks
make run        # build and run
make test       # go vet + unit tests
make selftest   # end-to-end checks in a real window
make app        # build/inks.app
make dmg        # dist/inks_<version>_<arch>.dmg
```

`make app` signs ad hoc with the hardened runtime, the same way releases are signed; see [Releasing](#releasing) to sign with a Developer ID.

## Essentials

| Keys | Does |
| --- | --- |
| ⌘P | Goto Anything: fuzzy-open files. Add `@` for symbols, `:` for a line, `#` for a word (`main.tf:40`, `app@render`) |
| ⇧⌘P | Command Palette: every command, by name |
| ⌘D / ⌃⌘G | Add the next occurrence / every occurrence as a cursor (⌘K ⌘D skips one) |
| ⇧⌘L | Split a selection into one cursor per line |
| ⌥-drag, ⌘-click | Column selection, extra cursor |
| ⌘L / ⇧⌘D / ⌃⇧K | Select line / duplicate line / delete line |
| ⌃⌘↑ ⌃⌘↓ | Move lines up / down |
| ⌘/ | Toggle comment |
| ⇧⌘N / ⇧⌘W | New window / close window (asks about unsaved files) |
| ⌥⌘2 / ⌥⌘3 / ⌥⇧⌘2 / ⌥⌘5 / ⌥⌘1 | Two columns / three columns / two rows / grid / single layout |
| ⌃1–4, ⌃⇧1–4 | Focus a group, move the file to a group |
| ⌘K ⌘B | Toggle the side bar |
| ⌘R / ⌃G | Goto symbol / goto line |
| ⌥⌘[ / ⌥⌘] | Fold / unfold (⌘K ⌘1–5 folds by level, ⌘K ⌘J unfolds all) |
| ⌘F2 / F2 | Toggle a bookmark / next bookmark |
| ⌃- / ⌃⇧- | Jump back / forward |
| ⌃Q / ⌃⇧Q | Record a macro / play it back |
| ⌃Space | Show completions (they also appear as you type) |
| ⌘B / ⇧⌘B | Build / choose a build |
| ⌃\` | Console |
| ⎋ | Close the current panel or collapse cursors |

More of the classic macOS bindings:

| Keys | Does |
| --- | --- |
| F12 or ⌥⌘↓ / ⇧⌘R | Goto definition / goto symbol in project |
| ⌘; / ⌃⌘P | Goto word in file / switch to a recent folder |
| ⌃M / ⇧⌘M / ⇧⌘J / ⇧⌘Space | Jump to matching bracket / select inside brackets (again: include them) / select by indentation / expand selection |
| ⇧⌘V / ⌘K ⌘V | Paste and indent / paste from history |
| ⌥⌘/ | Toggle block comment |
| ⌃T | Transpose characters or selections |
| ⌘K ⌘Space, ⌘K ⌘A, ⌘K ⌘X | Set mark, select to mark, swap with mark |
| ⌥⌘Q | Hard-wrap the paragraph at the first ruler (or 80) |
| ⌥⌘G / ⌥⌘E / ⇧⌘E | Find the word under the caret / replace next / use selection for replace |
| ⌘K ⌘C / ⌃⌥↑ ⌃⌥↓ | Center the caret / scroll a line |
| ⌥⌘↑ | Switch between header and source (or a test file) |
| ⌥⌘4 / ⌥⇧⌘3 | Four columns / three rows |
| ⌃⇧⌘F | Distraction-free mode |

Every command is also in the menu bar and the Command Palette. Hover a button for a description.

## Windows and tabs

- **File › New Window** (⇧⌘N) opens another window. **Open Folder…** uses the current window if it has no folder yet, and a new window otherwise. **Add Folder to Workspace…** adds to the current one, and **Duplicate Workspace** opens a new window with the same folders.
- **Drag a tab** to reorder it, onto another split group to move it there, or **out of the window** to open it in a new window where you drop it.
- **Right-click a tab** for Close, Close Others, Close Tabs to the Right, Close All, **Open in New Window**, Split Right or Move to Next Group, Move to another window, Copy Path, Copy Relative Path and Reveal in Finder.
- Opening a file that's already open in another window switches to it there instead of opening a second copy.
- Closing a window (⇧⌘W or its close button) asks about unsaved files first. Quitting keeps everything, every window included, for next time.

## Unsaved work

You never have to save a note to keep it. inks records every window, tab and unsaved change within about three seconds of typing, so a crash, a forced quit or a restart loses at most the last few seconds. Each launch also keeps the previous session as `Local/Session.previous.json` in the inks data folder, as a backup. Open and Save dialogs start in the folder you last used.

## Find and replace

**⌘F** opens a find box at the top right of the editor, for the current file. Each character you type jumps to the first match, and the box shows where you are ("3 of 12"). ↩ or ↓ goes to the next match, ⇧↩ or ↑ to the previous one, and ⌥↩ or **All** selects every match as a cursor. Esc closes the box.

The arrow at the box's left shows the Replace row, as **⌥⌘F** does. In the Replace field, ↩ replaces one match and ⌥↩ replaces all of them. Every match is also marked in the minimap. To search all the files in a folder, use **⇧⌘F** (see below).

**Selection matches:** select some text and the other places with the same text are marked.
- Same case: a light fill.
- Different case: an outline.
- A selected whole word, for example after a double-click, matches whole words only.
- Part of a word or a phrase matches anywhere.

The status bar shows the count, for example "5 matches (3 exact)", and the minimap marks the lines. `"highlight_case_insensitive_matches": false` marks exact-case matches only. `"highlight_selection_matches": false` turns the feature off.

Toggles: regex `.*` (⌥⌘R), case `Aa` (⌥⌘C), whole word `ab` (⌥⌘W), structural `{…}` (⌥⌘B), and preserve case `AB` (⌥⌘P).

- **Regex:** find `(\w+)_id`, replace `\U$1\E_ID` turns `user_id` into `USER_ID`.
- **Preserve case:** replacing `foo` with `bar` also turns `Foo` into `Bar` and `FOO` into `BAR`.

**Structural search** matches code by shape. `:[x]` matches anything with balanced `{}` `[]` `()` and quotes.

| Find | Replace | Effect |
| --- | --- | --- |
| `resource "aws_s3_bucket" :[name] {:[body]}` | `module :[name] {:[body]}` | Rewrites whole Terraform blocks, nested braces included |
| `foo(:[args])` | `bar(:[args])` | Renames calls, whatever the arguments |
| `instance_type = :[v\n]` | `instance_type = "t3.small"` | Replaces a value to the end of the line |

Other holes: `:[[x]]` is an identifier, `:[x.]` is non-space text, and `...` is anything unnamed.

## Search across files

**⇧⌘F** opens Search in the side bar. Results update as you type.

- **files to include:** `*.tf, modules/**`. **files to exclude:** `*.lock, vendor/**`. The `⋯` button shows or hides these fields.
- ⇧↩ adds a new line to the search, for multi-line matches.
- Each match and file has a checkbox. Replace All replaces only the checked ones, after asking.
- Hover a row to replace just that match or file (↻) or dismiss it (×). Click a match to open it.
- Open files change in the editor and stay unsaved. Other files are written directly. **Find › Undo Replace in Files** puts them back.
- F4 / ⇧F4 step through the results.

## Text tools

They're in **Edit › Text Tools**, or type `Text:` in the Command Palette. They act on the selection, or on the whole file when nothing is selected.

- **Sort Blocks:** orders Terraform/HCL, JSON or CSS blocks. Comments stay with their block.
- **Sort Blocks by Key…:** e.g. `^\w+\s+"[^"]*"\s+"([^"]*)"` sorts resources by name.
- **Sort Block Contents** sorts the attributes of the block under the cursor. **Align "="** lines up `=` like `terraform fmt`.
- Line tools: sort (natural, numeric, reverse), unique, `uniq -c`, `cut`, `tr`, `sed s/a/b/g`, keep or remove lines matching, join lines with a separator, remove blank lines, number lines.
- **Filter Through Command… (⌥⌘X):** pipes the selection through any shell command, for example `sort | uniq -c | sort -rn`, `awk -F, '{print $2}'`, `jq .` or `column -t`.

## Side bar

Files and folders show the icons of the File & Folder Icons extension for VS Code (file-icons), colored by type; `"sidebar_icons": false` turns them off. The listing follows the disk: files added, removed or renamed by other programs appear within a couple of seconds.

Right-click a file, a folder, or the space below them for:

- **Open**, Open to the Side, Open in New Window, Open in Default App, Reveal in Finder
- **Open Terminal Here**, **Open Claude Code Here**, **Open Codex Here**: a new iTerm2 window (or Terminal, if iTerm2 isn't installed) in that folder, running `claude` or `codex`. If your shell can't find one of them, the item is greyed out and marked "not found". Settings:
  - `"terminal_app"`: `"iTerm"` or `"Terminal"`
  - `"terminal_new_tab": true`: use a tab in iTerm2's front window instead of a new window
  - `"claude_command"`, `"codex_command"`: the command to run, which can be a full path

  These are also in Tools and the Command Palette, for the current file's folder.
- New File…, New Folder…, Rename…, Delete (to the Trash), Cut, Copy, Paste, Duplicate
- Copy Path, Copy Relative Path, Copy Name, Find in Folder…, Add or Remove Folder from Workspace, Expand All, Collapse All, Refresh

The buttons beside FOLDERS also expand and collapse every folder. They're also **View: Expand All Folders** and **View: Collapse All Folders** in the Command Palette. Expand All opens at most 500 folders.

The first time inks opens a terminal, macOS asks to let it control iTerm2 or Terminal.

## Markdown and Obsidian vaults

Markdown files get a toolbar with **Source | Reading** (⌥⌘V) and formatting buttons. **Markdown: Open Preview to the Side** (⌘K ⌘P, or View › Markdown Preview to the Side) shows the file rendered in the next column instead. The preview catches up a moment after you stop typing and scrolls along with the editor.

inks reads an [Obsidian](https://obsidian.md) vault the way Obsidian does. The vault is the nearest folder above the note that has an `.obsidian` folder in it, or else the workspace folder.

- **Wikilinks:** `[[Note]]`, `[[Note|shown text]]`, `[[Note#Heading]]`, `[[Note#^block]]` and embeds `![[Note]]` / `![[image.png]]`. Names match case-insensitively, `.md` is optional, and a name or partial path matches anywhere in the vault. When two notes have the same name, inks picks an exact vault path, then the one in the linking note's folder, then the shortest path. Attachments match by file name anywhere in the vault.
- Links are underlined in the editor. A link to a note that doesn't exist gets a dashed underline.
- **⌘-click or F12** on a link opens the note, at the heading or block if the link names one. This works on relative `[text](other.md)` links too. Following a link to a missing note offers to create it where Obsidian would put it (your "Default location for new notes" in `.obsidian/app.json`, otherwise beside the current note).
- **Completion:** type `[[` for a fuzzy list of note names and their frontmatter `aliases:`. Choosing an alias writes `[[Note|alias]]`. After `[[Note#`, the list shows that note's headings.
- **Backlinks:** a section at the foot of the side bar lists the notes that link to the current one, each with the line holding the link. Click one to open it at the link.
- **Renaming a note** (side bar › Rename…, or **Markdown: Rename Note…**) offers to update every wikilink and relative Markdown link to it, and says how many links in how many notes will change. In open notes the changes are edits you can undo. Other notes are rewritten on disk, atomically. Links keep their form: a bare name stays a bare name unless the new name is taken, and headings, aliases and `.md` are kept.
- **Reading view and preview:** wikilinks are clickable and missing ones are dimmed. Image embeds show inline, and note embeds show as a quoted block (one level deep, or just the embedded heading's section).
- The index of titles, aliases, headings and links is built in the background and kept current from the disk. It handles several thousand notes without stalling the editor.

`"wikilinks": false` turns all of this off. None of it applies to files that aren't Markdown.

## Git

In a git repository, the gutter marks lines added, changed or deleted since the last commit. The side bar colors files by status (M, A, U, D), and the status bar shows the branch (or `detached <commit>`).

- **Inline blame.** When the caret rests on a line, its author, date and commit summary appear dimmed after the text; changed lines say "Not committed yet". Typing hides it. Click it, or use **Git: Show Commit**, to open the commit's message and diff in a read-only tab. Turn it off with `"git_blame_inline": false` or **Git: Toggle Inline Blame**. Files over 1 MB are not blamed.
- **Open Changes.** **Git: Open Changes** (also in the tab and side bar right-click menus) shows the last commit and your text side by side in two read-only tabs, with rows lined up, removed lines in red, added ones in green and the changed part of a line brighter. The two sides scroll together.
- **Changes one at a time.** Click a change mark in the gutter to see the committed text, with **Revert Change** (put it back in the buffer, one undo step) and **Stage Change** (add just that change to the index). **Git: Next Change** (⌥F5) and **Git: Previous Change** (⇧⌥F5) move between changes, here and in Open Changes. **Git: Stage File** saves and runs `git add`; **Git: Revert File** asks, then replaces the text with the committed version (Undo brings yours back).

Outside a repository these commands just say so. Commits, pushes and branches are left to the terminal.

## Builds

**⌘B** runs the build for the current file, and **⇧⌘B** picks another one. inks saves first, then streams the output into a panel. Click a `file:line` reference to jump to it, or use F4 / ⇧F4. ⌃C cancels.

Built in: Go (build, run, test), Terraform (validate, fmt check, plan), Python, Node, TypeScript, shell, Ruby, Rust (cargo) and Make. Builds run in a login shell, so your PATH applies. Add your own in Settings:

```jsonc
"build_systems": [
  { "name": "Terraform: Plan (dev)", "cmd": "terraform plan -var-file=dev.tfvars", "ext": ["tf"] },
  { "name": "Lint", "cmd": "make lint", "needs": "Makefile" }
]
```

`cmd` can use `$file`, `$file_path`, `$file_name`, `$file_base_name` and `$folder`. `syntax` or `ext` limits a build to some files. `needs` names a file that must exist in the folder or a parent folder, and the build runs there.

## Format on save

Saving a Go or Terraform file runs `gofmt` (or `goimports` when it's installed) or `terraform fmt`. Other languages have formatters too, but they're off until you turn them on:

| Syntax | Formatter |
| --- | --- |
| Go | `goimports`, else `gofmt` |
| Terraform / HCL | `terraform fmt -` |
| Python | `ruff format`, else `black` |
| JavaScript, TypeScript, JSON, CSS, SCSS, Markdown, YAML | `prettier`, only in a project with a Prettier config file (`.prettierrc`, `prettier.config.js`…) |
| Shell | `shfmt` |

```jsonc
"format_on_save": true,                                // the master switch
"format_on_save_syntaxes": { "Python": true },         // merged with the defaults: Go and Terraform on
"format_on_save_only_if_clean": true,
"formatters": [
  { "syntax": ["Python"], "cmd": "black -q -", "needs": ["pyproject.toml"] },
  { "syntax": ["Go"], "cmd": "" }                       // "" turns a formatter off
]
```

A formatter reads the file on standard input and writes it to standard output; `$file` is the file's path. It runs with your login shell's PATH, in the file's folder, or where a `needs` file was found. Your formatters come before the built-in ones.

**Only if clean.** With `format_on_save_only_if_clean` (the default), a file is formatted on save only if it was already formatted when inks opened it, or is new. Someone else's unformatted repository isn't reformatted behind your back. **Format Document** formats a file anyway and opts it in for the rest of the session.

**It never blocks a save.** If the formatter is missing, fails, takes more than 3 seconds or prints nothing, the file is saved as it is and the status bar says why. Formatting is one undo step (⌘Z takes it back), and it changes only the lines that differ, so the caret and selections stay on the same code and the view doesn't scroll.

**Turning it off:**

- **Edit › Format on Save** (a checkmark) or **Edit: Toggle Format on Save** in the Command Palette turns it off everywhere.
- The status bar shows **Format on Save** when saving the current file will format it (**Format on Save: Off** when it won't). Click it to turn formatting off for this file until inks quits.
- **File › Save Without Formatting** (⌘K ⇧⌘S) saves once without formatting.
- `.inks-settings` in a project folder's root can turn it off for that project, entirely (`"format_on_save": false`) or per syntax (`"format_on_save_syntaxes": { "Go": false }`). It can't turn formatting on or add formatters, so a cloned repository can't make inks run anything.

**Edit › Format Document** and **Format Selection** run the formatter whatever the switches say. Format Selection formats the selected lines (the whole file when nothing is selected), which works for formatters that accept fragments, like `gofmt` and `terraform fmt`.

## Settings and key bindings

**inks › Settings (⌘,)** opens the defaults as a read-only reference beside your `Preferences.inks-settings`:

```jsonc
{
  "font_size": 14,
  "tab_size": 2,
  "translate_tabs_to_spaces": true,
  "rulers": [80],
  "color_scheme": "Monokai",   // or any scheme from a package
  "word_wrap": "auto",         // true, false, or "auto" for Markdown and plain text
  "draw_minimap": true,
  "trim_trailing_white_space_on_save": true
}
```

Built-in schemes: Mariner, Monokai, Sixteen Ocean, Solarized Dark, Solarized Light, Breakwater and Celestine. **inks › Color Scheme…** previews them as you move through the list.

Key bindings live in **inks › Key Bindings**:

```jsonc
[
  { "keys": ["super+shift+k"], "command": "delete_line" },
  { "keys": ["super+k", "super+s"], "command": "sort_blocks" },
  { "keys": ["ctrl+t"], "command": "filter_through_command" }
]
```

Command names are in the Command Palette entries and in `internal/ui/keymap.go`. Settings, key bindings, packages and the session are kept in `~/Library/Application Support/inks`.

## Plugins and packages

Plugins are Python 3 files in `Packages/<name>/` (**inks › Packages › Browse Packages**). They load when inks starts and reload when you save them. **Packages › New Plugin…** starts one:

```python
import datetime
import inks_plugin

class InsertDateCommand(inks_plugin.TextCommand):
    def run(self, edit):
        for r in self.view.sel():
            self.view.replace(edit, r, datetime.date.today().isoformat())
```

Run it from the console with `view.run_command('insert_date')`, or bind `insert_date` to a key. The console (⌃\`) runs Python, with `view`, `window` and `inks` predefined.

**inks › Packages › Install Package…** installs packages from the public package index, along with their dependencies. Packages can add Python commands and event listeners, palette entries (`.inks-commands`), key bindings (`.inks-keymap`, without `context` rules), snippets (`.inks-snippet`) and color schemes (`.inks-color-scheme` or `.tmTheme`). Packages written for the legacy `*.sublime-*` resource names work too.

### Language servers (LSP)

inks runs the [LSP](https://github.com/sublimelsp/LSP) package and its helper packages as they are, so every `LSP-*` server package works without inks knowing about it. Install them with **inks › Packages › Install Package…**: first `LSP`, then a helper per language, such as `LSP-gopls` (Go), `LSP-pyright` (Python), `LSP-yaml` (YAML) or `LSP-terraform` (Terraform). Their Python libraries come along. Some helpers download their server the first time you open a matching file (LSP-terraform fetches terraform-ls; LSP-pyright and LSP-yaml run `npm`, so they need Node.js). LSP-gopls uses `gopls` from your PATH (`brew install gopls`) when you set `"manageGoplsBinary": false` in its settings, or installs it with `go install` otherwise.

A server starts when you open a file it handles, in the background, and stops when inks quits. Where a server is active:

- errors and warnings are underlined and marked in the gutter, and the status bar names the server;
- resting the pointer on a symbol shows its documentation;
- completions come from the server;
- **F12** goes to the definition and **⇧F12** lists references;
- the Command Palette has the LSP commands: **LSP: Rename Symbol**, **LSP: Format File**, **LSP: Code Action** and more.

Configure LSP with **Preferences: LSP Settings** in the Command Palette, and each server with its own entry (for example **Preferences: LSP-gopls Settings**). Your changes go in `Packages/User/LSP.sublime-settings` and `Packages/User/LSP-gopls.sublime-settings`:

```jsonc
// LSP.sublime-settings
{ "lsp_format_on_save": true }

// LSP-gopls.sublime-settings
{ "command": ["gopls"], "settings": { "manageGoplsBinary": false } }
```

Format on save through a server also follows inks' own switches: `format_on_save` and the syntaxes in `format_on_save_syntaxes` (Go and Terraform by default). Add `"Python": true` there to format Python on save with a server.

To turn a server off, run **LSP: Disable Language Server Globally** (or **in Project**) from the Command Palette, or set `"enabled": false` in its settings. To turn LSP off entirely, remove the `LSP` package with **Packages › Remove Package…**.

## Project layout

```
cmd/inks/             entry point: window, file-open events, the inks command
internal/remote/      the socket the inks command talks to the app through
internal/ui/          window, editor view, panels, side bar, commands, menus,
                      builds, git, plugin host bridge, packages
internal/editor/      selections, motions and editing commands
internal/buffer/      text storage, edits and undo
internal/search/      literal, regex and structural matching
internal/texttools/   block sorting, alignment, line tools
internal/vault/       Obsidian vault index: wikilinks, aliases, headings, backlinks, rename
internal/syntax/      language detection and highlighting (chroma)
internal/theme/       color schemes, including package schemes
internal/plugins/     the embedded Python plugin host and inks modules
internal/pkgctl/      package index, install, upgrade
internal/linediff/    line diffs: gutter marks, hunks, side-by-side rows
internal/gitx/        git blame parsing, hunk patches for staging
internal/macmenu/     native macOS menu bar (Objective-C)
internal/settings/    defaults and the user settings file
internal/update/      update checks, download, checks and in-place install
```

## Testing

`make test` runs `go vet` and the unit tests. `make selftest` opens a window and drives the real app through 89 scripted checks: editing, search and replace, the menu bar, git, builds, layouts, folding, macros, plugins and more. It uses a throwaway profile and exits non-zero on failure. On a Mac at the lock screen, where no window can draw, `INKS_SELFTEST_OFFSCREEN=1 go test -run TestSelfTestOffscreen ./internal/ui` runs the same steps off-screen; the checks for extra windows and the menu bar fail there.

Useful environment variables:

- `INKS_USER_DATA=<dir>` uses another profile folder.
- `INKS_NO_SESSION=1` starts without restoring or saving the session.
- `INKS_SNAPSHOT=<prefix>` makes `make selftest` also save PNG renders of a few screens.
- `INKS_VAULT=<dir> go test ./internal/vault -run RealVault -v` times indexing a real vault and renames its most linked-to note in a temporary copy. The vault itself is only read.

## Releasing

Releases are published on [GitHub](https://github.com/inkstom/inks/releases) from your own Mac, with the [GitHub CLI](https://cli.github.com).

1. Update `VERSION` and add a section to `CHANGELOG.md`, then merge that to `main` with a pull request.
2. Tag the merged `main` and push the tag:

   ```bash
   git switch main && git pull
   git tag -a v1.0.1 -m "inks 1.0.1" && git push origin v1.0.1
   ```

3. Test, build, sign and notarize the disk image (one-time setup below) and write `dist/SHA256SUMS`, then publish both with the version's changelog section as the release notes:

   ```bash
   export INKS_SIGN_IDENTITY="Developer ID Application: THOMAS MICHAEL INKS (NZB75PW5GN)"
   export INKS_NOTARY_PROFILE=inks-notary
   make release
   awk '/^## 1.0.1 /{f=1;next} /^## /{f=0} f' CHANGELOG.md > dist/notes.md
   gh release create v1.0.1 --verify-tag --title "inks 1.0.1" --notes-file dist/notes.md dist/inks_1.0.1_arm64.dmg dist/SHA256SUMS
   ```

   Always attach `SHA256SUMS`: inks installs updates only from a release that has it, and only an image that matches it. Publish it as a normal release, not a pre-release, or inks won't offer it.

### Signing and notarization

`scripts/sign.sh` signs the app with the hardened runtime and [build-resources/inks.entitlements](build-resources/inks.entitlements), then signs the disk image, with a secure timestamp. Its one entitlement, `com.apple.security.automation.apple-events`, lets inks drive iTerm, Terminal and Finder through `osascript`; Gio, cgo and the Python plugin host need no others. `scripts/notarize.sh` (`make notarize`, or the end of `make release`) submits the disk image, prints Apple's log if it's rejected, staples the ticket to the image and checks it with `stapler validate` and `spctl`. One submission covers the image and the app inside it. Stapling changes the image, so take checksums after it.

| Variable | What it does |
| --- | --- |
| `INKS_SIGN_IDENTITY` | Signing identity; unset signs ad hoc (`-`) |
| `INKS_SIGN_KEYCHAIN` | Keychain to find the identity in (default: the search list) |
| `INKS_SIGN_KEYCHAIN_PASSWORD` | Unlocks `INKS_SIGN_KEYCHAIN` before signing |
| `INKS_NOTARY_PROFILE` | notarytool credentials profile; unset skips notarization in `make release` |
| `INKS_NOTARY_KEYCHAIN` | Keychain holding that profile (default: login) |

One-time setup:

1. Create a **Developer ID Application** certificate (Xcode › Settings › Accounts › Manage Certificates, or developer.apple.com). `security find-identity -v -p codesigning` should list it.
2. Create an App Store Connect API key (App Store Connect › Users and Access › Integrations › Team Keys, Developer access) and save it for notarytool:

   ```bash
   xcrun notarytool store-credentials inks-notary \
     --key ~/Downloads/AuthKey_ABC123DEFG.p8 --key-id ABC123DEFG \
     --issuer 00000000-0000-0000-0000-000000000000
   ```

3. To sign over SSH, where the login keychain stays locked, put the certificate (exported as a `.p12` with its private key) and the notary profile in a keychain of their own:

   ```bash
   KC=~/Library/Keychains/inks-signing.keychain-db
   security create-keychain -p "$KC_PASSWORD" $KC
   security set-keychain-settings -lut 21600 $KC   # lock after 6 hours idle
   security import DeveloperID.p12 -k $KC -T /usr/bin/codesign
   security set-key-partition-list -S apple-tool:,apple: -s -k "$KC_PASSWORD" $KC   # no GUI prompt
   security list-keychains -d user -s $KC ~/Library/Keychains/login.keychain-db
   xcrun notarytool store-credentials inks-notary --keychain $KC --key … --key-id … --issuer …
   ```

   Then release with `INKS_SIGN_KEYCHAIN=$KC INKS_SIGN_KEYCHAIN_PASSWORD=… INKS_NOTARY_KEYCHAIN=$KC`. If `find-identity` calls the certificate untrusted, install Apple's *Developer ID - G2* intermediate certificate from apple.com/certificateauthority.

Once a release is signed with a Developer ID, inks copies signed that way only accept updates signed by the same team.

## Continuous integration

`.gitea/workflows/` holds two Gitea Actions workflows:

- **CI** (every push to `main` and every pull request) runs on the Linux runner (`nuc-docker`): formatting, then `go vet` and unit tests for every package except `internal/ui` and `cmd/inks`, which need Cocoa. Run `make test app selftest` on a Mac for those.
- **Release** (tags `v*`, which must match `VERSION`): tests, then builds, signs, notarizes and publishes the disk image. It takes `INKS_SIGN_IDENTITY`, `INKS_SIGN_KEYCHAIN`, `INKS_NOTARY_PROFILE` and `INKS_NOTARY_KEYCHAIN` from repository variables and `INKS_SIGN_KEYCHAIN_PASSWORD` from a secret; without them the image is signed ad hoc.

Release needs a macOS [act_runner](https://docs.gitea.com/usage/actions/act-runner) registered with the label `macos` and running in host mode (not Docker), with the Xcode Command Line Tools installed. If the automatic token can't create releases, add a personal access token with repository write access as the `RELEASE_TOKEN` secret.

If inks saves you time, you can [buy me a coffee](https://buymeacoffee.com/inkstom).

## License

Apache-2.0, see [LICENSE](LICENSE). The side bar icons and their fonts are by their authors under the MIT, ISC and SIL OFL licenses; see [internal/icons/LICENSES.md](internal/icons/LICENSES.md).
