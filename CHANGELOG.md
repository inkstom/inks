# Changelog

## 1.5.0

- **Language servers:** install LSP and a helper such as LSP-gopls, LSP-pyright, LSP-yaml or LSP-terraform from **Packages › Install Package**, and the existing Sublime Text packages run as they are. Errors are underlined and marked in the gutter, hover shows docs, completions come from the server, F12 goes to the definition, ⇧F12 lists references, and Rename Symbol and Format File are in the Command Palette. Servers start when you open a matching file and stop when inks quits. LSP's format on save follows **Format on Save** and `"format_on_save_syntaxes"`. **Preferences: <Package> Settings** opens a package's defaults beside your own copy.
- **Format on save:** Go (goimports, else gofmt) and Terraform are formatted on save by default. Python (ruff or black), prettier (when the project has a Prettier config) and shfmt can be turned on per syntax in `"format_on_save_syntaxes"`, and `"formatters"` adds your own. Files are only formatted if they were already formatted when opened (`"format_on_save_only_if_clean"`), so other people's code isn't reformatted quietly. Easy to turn off: **Edit › Format on Save**, the status bar item (click it to turn it off for that file), **File › Save Without Formatting** (⌘K ⇧⌘S), or `"format_on_save": false` in a project's `.inks-settings`. **Format Document** and **Format Selection** run it by hand. A failing formatter never blocks a save, and formatting is one undo step.
- **Updates:** inks checks GitHub shortly after launch and then daily, and shows a new version in the status bar, with **Install and Relaunch**, the release notes and **Skip This Version** when you click it. Also **inks › Check for Updates…**. The download is checked against the release's `SHA256SUMS` and the app's code signature before it replaces the running copy. inks never offers older versions or pre-releases and sends nothing about you. Turn it off with `"update_check": false`. `make release` now writes `dist/SHA256SUMS`.
- **Git:** inline blame shows the caret line's author, date and commit summary (`"git_blame_inline"`, **Git: Toggle Inline Blame**); click it, or use **Git: Show Commit**, to see the commit. **Git: Open Changes** shows the file side by side with HEAD. Click a gutter mark to revert or stage that change. **Git: Next/Previous Change** (⌥F5, ⇧⌥F5), **Stage/Revert Change** and **Stage/Revert File**. A detached HEAD shows in the status bar.
- **Obsidian vaults:** `[[wikilinks]]` with aliases, headings and blocks, and `![[embeds]]`, resolve the way Obsidian does. Links are underlined, dashed when the note doesn't exist; ⌘-click or F12 follows them, and following a missing one offers to create the note. Typing `[[` completes note names, aliases and headings. Backlinks show at the foot of the side bar. **Rename Note** updates links across the vault. **Markdown: Open Preview to the Side** (⌘K ⌘P) is a live preview that follows your scrolling. Turn it all off with `"wikilinks": false`.
- **Signing:** inks is built for macOS 13 and later again (1.4.1 was built for macOS 27 only by mistake) and signed with the hardened runtime. `make notarize` notarizes and staples the disk image, and `make release` does it when `INKS_NOTARY_PROFILE` is set. Info.plist explains why inks sends Apple Events (Open Terminal Here and Move to Trash).
- inks › About inks has a Buy Me a Coffee link.
- Fixed: packages whose selectors use parentheses now match, and packages that copy a folder of their resources (the npm-based LSP helpers) install.
- Fixed: closing a window while it was still opening could crash inks.
- Fixed: Stage File right after saving could fail with "Unable to create index.lock", when a background git status was running at that moment.

## 1.4.1 — 2027-01-01

- Dependency updates: syntax highlighting moves to Chroma v3, plus newer regexp2, golang.org/x/image, x/sys and x/text.

## 1.4.0 — 2026-12-16

- **Markdown Reading view:** Markdown files get a toolbar under the tabs. **Source | Reading** switches to the file rendered and read-only: headings, emphasis, inline code and code blocks, links, lists and task lists, quotes, rules and tables. Links open in the browser, or in inks for local files. Also ⌥⌘V, **View › Markdown Reading View** and the tab's right-click menu.
- **Markdown formatting:** the toolbar, **Edit › Markdown** and the Command Palette make the selection (or the word at the caret) bold, italic, strikethrough, code or a link, and toggle each off again. Heading cycles `#` → `##` → `###` → none; bulleted, numbered and task lists and quotes toggle on the selected lines.

## 1.3.1 — 2026-11-11

- Fixed: the side bar's file list didn't scroll when the pointer was over the files (only over the empty space below them, which a long list doesn't have). A scroll bar thumb now shows when the list is longer than the side bar.

## 1.3.0 — 2026-11-07

- **Find is a box at the top right of the editor** (⌘F), like VS Code, instead of a panel at the bottom. It searches as you type and shows "3 of 12". Its options sit inside the field, it has up/down arrows for previous and next, and an arrow at its left shows the Replace row (⌥⌘F). Find and selection matches are marked in the minimap. ⇧⌘F still searches across files in the side bar.
- **Selection matches:** selecting text marks the same text elsewhere in the file. Exact-case matches get a light fill and other-case matches an outline. A selected whole word matches whole words only. The status bar counts them. Settings: `"highlight_selection_matches"`, `"highlight_case_insensitive_matches"`.

## 1.2.1 — 2026-10-23

- Closing the last tab leaves the window empty, showing a few shortcuts, instead of opening a new untitled tab in its place (which made the tab's × look broken). ⌘W in an empty window closes the window. Opening a folder in a new window no longer adds an untitled tab.

## 1.2.0 — 2026-10-23

- **Side bar right-click menus** for files, folders and the empty space: open (to the side, in a new window, in the default app), reveal in Finder, **open a terminal, Claude Code or Codex in that folder** (iTerm2, or Terminal), new file and folder, rename, delete to the Trash, cut/copy/paste and duplicate files, copy path / relative path / name, find in folder, add or remove workspace folders, collapse all and refresh. The terminal commands are also in Tools and the Command Palette.
- **The `inks` command**, like VS Code's `code`: `inks` opens the current folder in a window, `inks <folder>` opens a folder in its own window, and `inks <files>` opens files in the window whose folder holds them. Options: `-n` (new window), `-a` (add to the active window), `-g file:line:col`, `-w` (wait until closed, for `core.editor`) and `-` (standard input). inks starts if it isn't running. Install it with **Tools › Install 'inks' Command in PATH**.
- **Expand All and Collapse All** for the side bar: buttons beside FOLDERS, right-click menu items and Command Palette commands.
- Open Terminal / Claude Code / Codex Here open a **new terminal window** (`"terminal_new_tab": true` for a tab in iTerm2). Claude Code and Codex are **greyed out when your shell can't find them**.
- Side bar icons sit closer to the names, centered in a fixed slot so names line up.
- Nested files and folders are indented half as far.

## 1.1.0 — 2026-10-15

- **File icons** in the side bar and in Search results: the icon set of the File & Folder Icons extension for VS Code (file-icons), with about 2,200 extensions and 770 file names. Turn it off with `"sidebar_icons": false`.
- **The side bar stays current:** files and folders added, removed or renamed on disk show up within a couple of seconds, and Goto Anything lists them too. **View: Refresh Folders** forces a re-read.
- **Multiple windows:** File › New Window (⇧⌘N), Close Window (⇧⌘W), Add Folder to Workspace, Duplicate Workspace, Close Folder, and recent folders in Open Recent. Open Folder uses a new window when the current one already has a folder.
- **Tabs:** drag to reorder or to move to another split group, and drag out of the window to open the file in a new window under the pointer. Right-click a tab for close actions, Open in New Window, splitting, moving to another window, copying its path and Reveal in Finder.
- Opening a file that's already open in another window switches to it there.
- Closing a window asks about unsaved files. Quitting restores every window next time, and clicking the Dock icon with no windows open opens one.
- The first click in an inactive window acts right away, so you can drag a tab or place the caret without activating the window first.
- **Unsaved work survives crashes:** the session is saved within about three seconds of a change, written atomically, and saved on kill and logout signals. Each launch keeps the previous session as `Session.previous.json`.
- **Open and Save dialogs** start in the folder you last used, remembered across launches.
- **More classic key bindings:** goto definition (F12), goto symbol in project (⇧⌘R), goto word (⌘;), switch folder (⌃⌘P), bracket jump and selection (⌃M, ⇧⌘M), expand to indentation (⇧⌘J) and scope (⇧⌘Space), paste and indent (⇧⌘V), paste from history (⌘K ⌘V), block comments (⌥⌘/), transpose (⌃T), marks (⌘K ⌘Space/A/X), hard wrap (⌥⌘Q), find under caret (⌥⌘G), replace next (⌥⌘E), center caret (⌘K ⌘C), scroll lines (⌃⌥↑↓), header/source switch (⌥⌘↑), 4 columns and 3 rows, and distraction-free mode (⌃⇧⌘F).
- Fixed: after a document was restored, the first keystroke could move the caret to the start of the line.
- Fixed: on Macs set to prefer tabs (or with View › Show Tab Bar on), macOS added its own title-only tab bar under the title bar and merged new windows into it as tabs. inks now opts out of macOS window tabbing, since it has its own tabs.

## 1.0.0 — 2026-10-13

First release of the native inks: one Go binary drawing with [Gio](https://gioui.org), with no web view. The app is about 18 MB.

- **Editing:** multiple cursors (⌘D, ⌃⌘G, ⇧⌘L, ⌥-drag, ⌘-click), line and comment commands, auto-indent and bracket pairing, accent keys and input methods, word wrap, indent guides, minimap, code folding, bookmarks, jump back/forward, macros, autocomplete and snippets.
- **Layout:** tabs with preview tabs, split layouts (2 or 3 columns, 2 rows, a 2×2 grid), a resizable side bar, and a native macOS menu bar built from your key bindings.
- **Navigation:** Goto Anything (`@` symbols, `:` lines, `#` words) and the Command Palette.
- **Find and replace:** regex, case, whole word, preserve case, and structural search with `:[holes]` for balanced code blocks such as Terraform resources.
- **Search across files** in the side bar: live results, include/exclude globs, per-match and per-file checkboxes, previews, Replace All with confirmation, and Undo Replace in Files.
- **Text tools:** sort Terraform/HCL, JSON and CSS blocks, align `=`, sort/uniq/cut/tr/sed/grep, join lines, and Filter Through Command.
- **Git:** change marks in the gutter, file status in the side bar, and the branch in the status bar.
- **Builds (⌘B):** Go, Terraform, Python, Node, TypeScript, shell, Ruby, Rust and Make, plus your own in settings; streaming output with clickable errors.
- **Python plugins**, a console, and packages from the public package index, including their commands, key bindings, snippets and color schemes.
- Files reload when changed on disk, and unsaved work survives quitting (hot exit).
