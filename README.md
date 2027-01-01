# inks

A fast, keyboard-driven text editor for code and prose. inks is a native macOS app written in Go. It draws its own UI with [Gio](https://gioui.org), so there's no web view; the app is about 18 MB.

## Install

Download `inks_<version>_arm64.dmg` from the [releases](https://github.com/inkstom/inks/releases), open it and drag **inks** to Applications.

inks is signed ad hoc, not by an Apple developer account, so the first launch is blocked. Right-click inks in Applications and choose **Open**, or allow it in **System Settings › Privacy & Security**. To skip the check for a copy you built or trust:

```bash
xattr -dr com.apple.quarantine /Applications/inks.app
```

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

Requires macOS 12 or later, Go 1.27+, and the Xcode Command Line Tools (`xcode-select --install`). Python 3 is only needed for plugins.

```bash
make            # build/inks
make run        # build and run
make test       # go vet + unit tests
make selftest   # end-to-end checks in a real window
make app        # build/inks.app
make dmg        # dist/inks_<version>_<arch>.dmg
```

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

In a git repository, the gutter marks lines added, changed or deleted since the last commit. The side bar colors files by status (M, A, U, D), and the status bar shows the branch.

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
internal/linediff/    line diffs for the git gutter
internal/macmenu/     native macOS menu bar (Objective-C)
internal/settings/    defaults and the user settings file
```

## Testing

`make test` runs `go vet` and the unit tests. `make selftest` opens a window and drives the real app through 57 scripted checks: editing, search and replace, the menu bar, git, builds, layouts, folding, macros, plugins and more. It uses a throwaway profile and exits non-zero on failure.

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

3. Test and build the disk image, then publish it with the version's changelog section as the release notes:

   ```bash
   make release
   awk '/^## 1.0.1 /{f=1;next} /^## /{f=0} f' CHANGELOG.md > dist/notes.md
   gh release create v1.0.1 --verify-tag --title "inks 1.0.1" --notes-file dist/notes.md dist/inks_1.0.1_arm64.dmg
   ```

## Continuous integration

`.gitea/workflows/` holds two Gitea Actions workflows:

- **CI** (every push to `main` and every pull request) runs on the Linux runner (`nuc-docker`): formatting, then `go vet` and unit tests for every package except `internal/ui` and `cmd/inks`, which need Cocoa. Run `make test app selftest` on a Mac for those.
- **Release** (tags `v*`, which must match `VERSION`): tests, then builds and publishes the disk image.

Release needs a macOS [act_runner](https://docs.gitea.com/usage/actions/act-runner) registered with the label `macos` and running in host mode (not Docker), with the Xcode Command Line Tools installed. If the automatic token can't create releases, add a personal access token with repository write access as the `RELEASE_TOKEN` secret.

## License

Apache-2.0, see [LICENSE](LICENSE). The side bar icons and their fonts are by their authors under the MIT, ISC and SIL OFL licenses; see [internal/icons/LICENSES.md](internal/icons/LICENSES.md).
