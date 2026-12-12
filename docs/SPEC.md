# `screeny` Baseline Specification (`v1.1`)

This document is the reverse-engineered baseline specification of `screeny` (`ver = "1.1"`). It captures the exact current behavior, UI geometry, color/shading mechanics, mouse and keyboard interactions, windowing model, embedded VT emulator, and session protocol as the foundation for future extensions.

---

## 1. Product Philosophy & Ease of Use

`screeny` combines the detachable session model of GNU `screen(1)` with a **Borland C++ / Turbo Vision 2.0** text-mode windowing UI, designed to be immediately usable without memorizing cryptic escape sequences while remaining fast for keyboard-driven workflows.

### Core Ease-of-Use Principles
1. **Zero-friction startup**: The first window (`0`) launches **zoomed (full-desktop)** so users get a full terminal immediately, framed by self-documenting chrome (top menu bar, window tabs, clickable F-key bar).
2. **Three parallel control paths**: Every major action is accessible via:
   - **Mouse** (menus, tabs, bottom F-key buttons, title-bar gadgets, edge/corner resize, wheel scroll).
   - **Prefix-free Function Keys** (`F1`–`F12`) for one-press access.
   - **Classic `Ctrl-A` prefix & `:` command line** for `screen(1)` muscle memory (with `Ctrl-A` + F-key passing the F-key through to the child application).
3. **Inline discoverability**:
   - Default/selected 3D dialog buttons highlighted (`bold white on_green` vs `black on_green`).
   - Pressing `Ctrl-A` replaces the bottom bar with a live green `Ctrl-A:` cheat sheet.
   - Entering Copy Mode (`F7` / `C-a [`) or Keyboard Move/Size (`C-a m`) displays inline keybinding prompts on row `rows-1`.
   - Menu items display their primary shortcut right-aligned inside the dropdown.
4. **Safety against accidental loss**:
   - Destructive operations (`Kill window`, `[■]` close button, `Quit session`) prompt with a centered modal confirmation (`Confirm` dialog).
   - Clicking an unfocused window's `[■]` or `[↑]`/`[↕]` coordinates focuses the window *first* without immediately closing or zooming it (`wasHot` guard).
   - Transient feedback banners (`say()`) highlight errors and confirmations for `2500 ms` in bold yellow on red.
5. **Single static binary**: Zero external Go dependencies (`CGO_ENABLED=0`), embedded `xterm-256color` VT emulator, and native Linux/macOS PTY allocation.

---

## 2. Screen Layout & Visual Architecture

The terminal enters alternate screen mode (`\x1b[?1049h`) with hidden hardware cursor by default (`\x1b[?25l`), SGR extended mouse reporting (`?1000h`, `?1006h`), button-motion drag tracking (`?1002h`), and Kitty keyboard reporting (`\x1b[>26u`: all keys, event types, and associated text). On exit, `\x1b[<u` restores the prior Kitty keyboard mode.

Coordinates are 0-indexed `(row, col)` across `rows × cols` (default `24 × 80` until `TIOCGWINSZ` / `stty size` updates them).

```text
Row 0        ┌──────────────────────────────────────────────────────────────────────────────┐
             │  Screen   Window   Edit   Options   Help                      main  23:45   │
Rows 1..     ├──────────────────────────────────────────────────────────────────────────────┤
  rows-3     │░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░│
(hh =        │░╔══[■]═══════════════════ sh ═════════════════════0═[↕]╗░░░░░░░░░░░░░░░░░░░░░│
 rows - 3)   │░║$ ls -la                                              ║▒▒  <-- 50% shadow   │
             │░║...                                                   ║▒▒                   │
             │░└─────────────────────────────────────────────────────┘▒▒                   │
             │░░░▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒                   │
Row rows-2   ├──────────────────────────────────────────────────────────────────────────────┤
             │  0*sh   1 vim   2!build                                                      │
Row rows-1   ├──────────────────────────────────────────────────────────────────────────────┤
             │ F1Help F2New F3Prev F4Next F5List F6Name F7Copy F8Paste F9Tile F10Menu F12Det│
             └──────────────────────────────────────────────────────────────────────────────┘
```

### Region Breakdown

| Region | Row(s) | Style & Contents |
|---|---|---|
| **Menu Bar** | `0` | Background `black on_c7`. Left-aligned menu titles (`MX`: cols `1, 10, 19, 26, 36`) with `" <Title> "` (`black on_c7`, or `black on_green` when open). Right-aligned session name and 24-hour clock: `" <NM>  HH:MM "` (`time.Now().Format("15:04")`). |
| **Desktop** | `1 .. rows-3` | Height `hh = rows - 3`. Filled with Unicode light-shade stipple `'░'` (`U+2591`) in `blue on_c7`. Hosts windows in back-to-front z-order (`W[0]` .. `W[len(W)-1]`). |
| **Tab Strip** | `rows - 2` | Background `black on_cyan`. Lists windows sorted by window number `v.n` starting at col `1`, separated by 1 space. Format: `" <n><mark><title> "` (max `24` runes). Focused: `mark='*'`, `bold white on_blue`. Alerted background (`v.fl`): `mark='!'`, `bold yellow on_red`. Normal background: `mark=' '`, `black on_cyan`. Clickable spans stored in `TB`. |
| **Status / Hint Bar** | `rows - 1` | Priority order:<br>1. **Active message** (`MSG != ""`): full-width `bold yellow on_red`, expires after `2500 ms` (`MT`).<br>2. **`Ctrl-A` prefix active** (`PFX == true`): full-width `black on_green` cheat sheet (`Ctrl-A:  c new   n next   p prev   0-9 window   d detach   k kill   [ copy   ] paste   ? help   Esc cancel`).<br>3. **Mode overrides**: Copy Mode or `kmove` prompt.<br>4. **Default F-key bar**: `black on_c7` with `red on_c7` key labels (`F1`–`F10`, `F12`) and clickable spans (`SB`). `F11` is intentionally omitted from the bar to fit 80 columns. Spacing adapts: `sp = 1` if `cols >= 90` (else `0`), `gap = 2` if `cols >= 100` (else `1`); items stop if `sx+tw > cols`. |

---

## 3. Window Shadowing & 256-Color Shading Engine

`screeny` renders **character-preserving translucent drop shadows** rather than opaque black rectangles (`src/term.go`, `src/ui.go`).

### Shadow Geometry (`shadow(r, c, h, w, maxr)`)
- **Right shadow strip**: `2` columns wide at `(r+1, c+w)`, height `max(0, min(h-1, maxr-r))`.
- **Bottom shadow strip**: `w` columns wide at `(r+h, c+2)`, height `1` row (drawn only if `r+h <= maxr`).
- **Clipping bounds (`maxr`)**:
  - Windows clip at `maxr = rows - 3` (shadows stop above the tab strip).
  - Dropdown menus and modal panels clip at `maxr = rows - 1` (shadows cast over windows and the tab strip, stopping above the bottom status bar).
  - Out-of-bounds cells (`< 0` or `>= rows`/`cols`) are clipped by `shadeRect`.

### Shading Algorithm (`shadeRect` / `shadeStyle(..., 0.5)`)
1. Preserves each underlying cell's rune `r` (e.g., `'░'` on desktop, or text/borders of lower windows) and non-color attributes (`dim`, `italic`, `ul`).
2. If `reverse` (`attr & 16`) is active, swaps `fg` and `bg` (defaulting unset `fg` to `7`, unset `bg` to `0`) and clears the `reverse` bit before darkening.
3. Resolves each color to RGB:
   - Default `fg`: `{224, 224, 224}` (or `{255, 255, 255}` if bold).
   - Default `bg`: `{0, 0, 0}`.
   - Palette `0..7` with `bold` flag promotes to `8..15` (`xterm16` table).
   - Palette `16..231`: 6×6×6 cube (`[0, 95, 135, 175, 215, 255]`).
   - Palette `232..255`: 24-step grayscale ramp (`8 + (c-232)*10`).
4. Multiplies R, G, B by `keep = 1 - amt` (`0.5` for `50%` darkening) and maps to the nearest xterm-256 index (`nearest256`, choosing the minimum squared Euclidean distance across the 6×6×6 cube and 24-step grayscale ramp).
5. Interns the darkened style string and caches `(styleID << 8) | quantizedPct` in `shadeCache`.

---

## 4. Menus & Navigation (`domenu`)

### Menu Structure

| Menu (`mn`) | Col (`MX`) | Items (`mi`) | Action | Displayed Key |
|---|---|---|---|---|
| **Screen** | `1` | `New window` | `new` | `F2` |
| | | `New window running...` | `newcmd` | — |
| | | `Rename window...` | `rename` | `F6` |
| | | `Kill window` | `kill` | `C-a k` |
| | | *separator* (`-`) | — | — |
| | | `Detach (keeps running)` | `detach` | `F12` |
| | | `Quit session` | `quit` | `C-a Q` |
| **Window** | `10` | `Next window` | `next` | `F4` |
| | | `Previous window` | `prev` | `F3` |
| | | `Last used window` | `other` | `C-a C-a` |
| | | `Select window...` | `list` | `F5` |
| | | `Sessions...` | `sessions` | — |
| | | *separator* (`-`) | — | — |
| | | `Tile in a grid` | `tile` | `F9` |
| | | `Tile stacked` | `tileh` | `C-a S` |
| | | `Tile side by side` | `tilev` | `C-a \|` |
| | | `Cascade` | `cascade` | — |
| | | `Zoom / restore` | `zoom` | `F11` |
| | | `Move / resize with keys` | `move` | `C-a m` |
| **Edit** | `19` | `Scrollback / copy mode` | `copy` | `F7` |
| | | `Paste` | `paste` | `F8` |
| | | `Save screen to file` | `hardcopy` | `C-a h` |
| | | `Clear screen` | `clear` | `C-a C` |
| | | `Send Ctrl-A` | `sendctl` | `C-a a` |
| **Options** | `26` | `[x]` / `[ ] Monitor background output` | `monitor` | `C-a M` |
| | | `Redraw screen` | `redraw` | `C-a l` |
| | | `Command line...` | `cmd` | `C-a :` |
| | | `Window info` | `info` | `C-a i` |
| **Help** | `36` | `Help: keys and mouse` | `help` | `F1` |
| | | `About` | `about` | `C-a v` |

### Dropdown Geometry & Behavior
- **Position & size**: Row `1`, width `mw = max(runeLen(mlabel(it)) + runeLen(it.key)) + 8`, column `mc = max(0, min(MX[miIdx], cols - mw - 2))`, height `len(its) + 2`.
- **Frame**: `shadow(1, mc, len(its)+2, mw, rows-1)` + `black on_c7` fill + inset single-line box `drawBox(1, mc+1, len(its)+2, mw-2, ...)`. Separators draw as `├───┤`.
- **Items**: Highlighted row (`i == ii`) uses `black on_green`. Unselected rows use `black on_c7`. Mnemonic letters remain keyboard-selectable but are not visually highlighted. Shortcut key is right-aligned at `mc + mw - runeLen(it.key) - 3`.
- **Keyboard controls**:
  - `Left` / `Right`: switch menu (`miIdx`), resetting item selection `ii = 0`.
  - `Up` / `Down`: move selection `ii` wrapping around and skipping separators.
  - `Enter`: execute `its[ii].action`.
  - `Esc` / `F10`: close menu (`MO = -1`).
  - Single-rune key: case-insensitive match against the first rune of `it.label` (note: for `monitor`, matches `'m'` from `"Monitor background output"`, not `'['` from `mlabel`).
- **Mouse controls**:
  - Click or drag onto row `0` menu header switches active dropdown immediately.
  - Click or drag over dropdown rows moves selection `ii` and records timestamp `ct`.
  - Release over a valid item triggers `goRun`, enforces a minimum `90 ms` highlight dwell from `ct` so the selection flash is visible, then executes the action.
  - Click or release outside menu bar and dropdown closes the menu.
- **Background pumping**: `domenu` calls `pumpall()` on every `100 ms` tick so background windows stay alive while a menu is open.
- **Cursor suppression**: `drawwin` suppresses `setCurs` while `MO >= 0`, and `domenu` calls `hideCurs()` before `flush()` so the underlying window's cursor never shows through open menus.

---

## 5. Modal Dialogs & Overlays

All modal panels share `panel(r, c, h, w, ttl)` (`src/ui.go`):
- Drop shadow `shadow(r, c, h, w, rows-1)`.
- Fill `black on_c7` with double-line border `╔═╗║╚╝` in `bold white on_c7`.
- Close gadget `[■]` at `(r, c+2..c+4)` (`■` in `bold green on_c7`).
- Centered title `ttl` truncated to `w-10` runes.
- 3D shadow buttons (`drawbtn`): `"  <lbl>  "` on `on_green` (`bold white` when focused/selected, `black` otherwise, without single-character highlighting), with `▄` on right and `▀` along bottom+1 in `black on_c7`. While pressed (`btnPress`), the green button face shifts 1 column right over the `▄` shadow and clears the bottom `▀` shadow and left column to `black on_c7` spaces.
- Button activation (mouse release over the armed button, or Enter/Space/hotkey) redraws the pressed look and holds it for `120 ms` before the dialog closes, so a fast mouse click still visibly shows the pressed state.
- Non-text-input modal dialogs (`yn`, `pick`, `note`, `sessionsDialog`) call `hideCurs()` before `flush()` so the underlying window cursor never leaks through.

### Dialog Types

| Function | Purpose | Layout & Controls |
|---|---|---|
| `ask(ttl, lbl, init)` | Single-line text prompt (`newcmd`, `rename`, `hardcopy`, `cmd`, copy-mode `/`). | Centered, `h=8`, `w = min(cols-4, max(44, runeLen(lbl)+6))`. Blue input field (`bold white on_blue`) with horizontal scroll indicators `◄`/`►` (`bold green on_blue`). `Tab`/`Shift-Tab` cycles focus across input → `OK` → `Cancel` (`Left`/`Right` between buttons; `Space`/`Enter` activates focused button; cursor visible only when input is focused). Keys (when input focused): `Enter` accept, `Esc` cancel, `BS`, `Del`, `Left`/`Right`, `Home`/`Ctrl-A`, `End`/`Ctrl-E`, `Ctrl-U` clear, printable runes. Mouse: `[■]`, `OK`/`Cancel` press-and-release, input click refocuses input, or click outside cancels. |
| `yn(q)` | Yes/No confirmation (`kill`, `[■]` close, `quit`). | Centered, `h=7`, `w = min(cols-4, max(38, runeLen(q)+6))`, title `"Confirm"`. `Tab`/`Shift-Tab`/`Left`/`Right` switches between `Yes` and `No`; `Space`/`Enter` activates focused button; `y`/`Y` → `true`; `n`/`N`/`Esc`/`eof` → `false`. Mouse: `[■]`, `Yes`/`No` press-and-release, or click outside → `false`. |
| `pick(ttl, items, sel)` | Scrollable item selector (`F5` / `list` window picker). | Centered, `vh = min(len(items), rows-8)`, `h = vh+2`. List rows in `black on_cyan`; selection in `bold white on_green`. Keys: `Up`/`Down`/`wheelup`/`wheeldown`, `PgUp`/`PgDn`, `Home`/`End`, `Enter` accept, `Esc` cancel, single-rune match jumps to first item starting with that rune. Mouse: click row selects immediately; `[■]` or click outside cancels. |
| `note(ttl, lines)` | Scrollable read-only text viewer (`F1` Help, `About`, `Window info`). | Centered, `vh = min(len(lines), rows-7)`, `h = vh+3`. The About dialog omits the close hint and its footer row (`h = vh+2`) unless it must scroll. Footer `"Up/Down scroll, Esc or any key closes"` when `len(lines) > vh`, or `"Esc or any key closes"` when everything fits, in `c8 on_c7`. Keys/Mouse: `Up`/`Down`/`wheelup`/`wheeldown`/`PgUp`/`PgDn` scroll; any other key or click closes. |
| `sessionsDialog(items)` | Compact multi-select session closer (`Window` → `Sessions...`). | Centered, `vh = min(5, len(items), max(1, rows-10))`, `h = vh+5`, `w = max(29, min(cols-4, min(56, lw)))`, title `"Sessions"`. Rows show `[ ]` / `[x] <name> (Attached\|Detached)` with `▲`/`▼` scroll indicators when `len(items) > vh`. `Tab`/`Shift-Tab` cycles focus across list → `Close` → `Cancel` (`Left`/`Right` between buttons); buttons use standard 3-column face spacing (`2` blank cols after `▄`). Keys: `Up`/`Down`/`wheelup`/`wheeldown`, `PgUp`/`PgDn`, `Home`/`End`, `Space` toggle/activate, `Enter` confirm/activate, `Esc` cancel. Mouse: row click focuses list & toggles, `Close`/`Cancel`/`[■]`/outside click. Excludes current session when `ss != nil`. |

### About Dialog

- `Help` → `About` and `C-a v` display the application version and source-controlled build number inline as `screeny <ver> (build <buildNum>)`.
- The build number starts at `1000` and increments by `1` for each GitHub-bound change commit. Builds and cross-compilation from the same source revision share the same number.

---

## 6. Windowing System & Layout Management

### Window Model (`window` struct)
- `id`: internal PTY handle (`1, 2, ...`).
- `n`: lowest available non-negative integer window number (`0, 1, 2, ...`).
- `r, c, h, w`: outer frame geometry (interior PTY dimensions are `(h-2) × (w-2)`).
- `ti`: explicit user-assigned title (set by `F6` Rename or `:title`).
- `nm`: fallback name (executable basename of `$SHELL` or first token of `cmd`).
- `off`: current scrollback offset (`0` = live screen).
- `fl`: background activity/bell alert flag.
- `zm`: zoomed (maximized to full desktop `1, 0, hh, cols`) state.
- `sr [4]int`: saved unzoomed rectangle `{r, c, h, w}`.
- `rt int64`: last resize timestamp (ms) used to throttle drag PTY resizes (`>60 ms`) and suppress false activity alerts for `700 ms` after resize.

### Title Precedence (`wtitle`)
1. Explicit user title (`v.ti`) if non-empty.
2. Child terminal OSC `0`/`2` title (`ptyGetInfo(v.id).title`) if non-empty.
3. Initial command/shell basename (`v.nm`).
- When `v.off > 0`, the window title bar displays `" <title> [history -<off>] "`.

### Initial Placement & Cascading (`defrect`)
- **First window (`len(W) == 0`)**: opens zoomed (`zm = true`) filling `{1, 0, hh, cols}`, with `sr` initialized to `defrect(0)`.
- **Subsequent windows (`k = nn`)**:
  - `h = min(max(8, (hh*3)/4), hh)`
  - `w = min(max(24, (cols*3)/4), cols)`
  - `m = k % 6`
  - `r = min(1+m, 1+hh-h)`, `c = min(m*3, cols-w)`

### Window Chrome (`drawwin`)
- **Minimum window size**: `16` columns × `5` rows.
- **Border styles**:
  - **Focused (`hot`)**: double-line `╔═╗║╚╝` in `bold white on_blue`; gadgets & grips in `bold green on_blue`.
  - **Moving/Resizing (`DRG.v.n == v.n` or `KMV == v.n`)**: single-line `┌─┐│└┘` in `bold green on_blue`.
  - **Inactive**: single-line `┌─┐│└┘` in `c7 on_blue`.
- **Gadgets (drawn when `hot`)**:
  - Close `[■]` at `(v.r, v.c+2 .. v.c+4)` when `w >= 12`.
  - Zoom/Restore `[↑]` (unzoomed) or `[↕]` (zoomed) at `(v.r, v.c+w-5 .. v.c+w-3)` when `w >= 12`.
  - Window number `<n>` at `(v.r, v.c+w-7)` when `w >= 16`.
  - Bottom corner resize grips `└─` (`c .. c+1`) and `─┘` (`c+w-2 .. c+w-1`) when `w >= 6`.
- **Hardware cursor**: placed only for the focused window when `i.curs == true && v.off == 0`, clamped to interior `(v.r+1+min(i.cy, h-3), v.c+1+min(i.cx, w-3))`.

### Focus, Z-Order & Monitoring
- `W` stores windows back-to-front; `W[len(W)-1]` is always the active/focused window.
- `focus(x)` records previous focused `n` in `LAST`, moves `x` to the end of `W`, and clears `x.fl`.
- `cyc(d)` cycles forward/backward in `sortedWins()` order (ascending `v.n`, wrapping).
- **Activity & Bell Monitoring (`pumpall`)**:
  - If `MON == true`, non-focused windows receiving PTY output >`700 ms` after `x.rt` set `x.fl = true`.
  - Any `BEL` (`0x07`) in a background window unconditionally sets `x.fl = true` and displays `"Bell in window <n>"`.
- **Exit behavior**: closing or terminating the last remaining window triggers `panic(exitErr(0))` to exit cleanly.

### Layout Operations
- **Grid tile (`tile(0)`, `F9`, `C-a T`)**: `nc = ceil(sqrt(n))`, `nr = ceil(n/nc)`; last row distributes `cols` evenly across remaining windows; clears `zm`.
- **Stacked tile (`tile(1)`, `C-a S`)**: `nc = 1`, `nr = n`; full-width horizontal strips; clears `zm`.
- **Side-by-side tile (`tile(2)`, `C-a |`)**: `nc = n`, `nr = 1`; full-height vertical columns; clears `zm`.
- **Cascade (`cascade()`)**: resets all windows in `sortedWins()` order to `defrect(i)`; clears `zm`.
- **Zoom / Restore (`zoomx(x)`, `F11`, `C-a Z`)**: toggles `x.zm`, saving/restoring `x.sr`.
- **Terminal resize (`relayout()`)**: updates zoomed windows to `{1, 0, hh, cols}`, clamps unzoomed windows into `[1..1+hh-h, 0..cols-w]`, and calls `fitpty` (`TIOCSWINSZ` + `vt.resize`).
- **Keyboard Move/Size (`kmove`, `C-a m`)**:
  - Move: `Arrows` or `h,j,k,l` (clears `zm`).
  - Resize: `Shift+Arrows`, `Alt+Arrows`, `H,J,K,L`, or `-`, `+`, `=`, `<`, `>` (min `16×5`, clears `zm`, calls `fitpty`).
  - Exit: `Enter`, `Esc`, `q`, `Space`.

---

## 7. Mouse Support (`term.go`, `ui.go`)

### Terminal Mouse Protocol
- Enables SGR (`1006`), normal button tracking (`1000`), and button-motion drag (`1002` via `setDrag(true)`).
- Decodes SGR `\x1b[<bt;x;yM|m` into 0-based `(mouseR, mouseC)` with event names:
  - `click` (`bt&3 == 0`, `M`), `rclick` (`bt&3 == 2`, `M`), `drag` (`bt&32 != 0`, `M`), `release` (`m`), `wheelup` (`bt&64 != 0 && bt&1 == 0`), `wheeldown` (`bt&64 != 0 && bt&1 != 0`).
- **Note**: In main `mouse(k)`, `rclick` currently falls through the same path as `click` (focus/hit); there is no context menu yet.

### Hit-Testing & Interaction Rules (`mouse(k)`)
1. **Active drag (`k == "drag"` / `"release"`)**:
   - `"move"` mode clamps `(r, c)` within `[1..1+hh-v.h, 0..cols-v.w]`.
   - `"size"` mode adjusts `v.w`, `v.c` (left edge), and/or `v.h` (bottom edge), enforcing minimum `16×5`, throttling `fitpty` to `>60 ms` during drag and calling `fitpty` on `"release"`.
2. **Scroll wheel (`wheelup` / `wheeldown`)**:
   - Hits topmost window under `(mouseR, mouseC)` **without changing focus**.
   - If child is in alternate screen (`i.alt == true`), sends 3 `up` or `down` arrow key sequences (`ptyKey`) per wheel tick.
   - Otherwise adjusts `v.off` by `±3` lines clamped to `[0, i.sb]`.
3. **Chrome clicks**:
   - `r == 0`: opens menu if `menuat(c) >= 0`.
   - `r == rows-1`: runs `SB` bottom-bar button action at `c`.
   - `r == rows-2`: focuses `TB` tab window at `c`.
4. **Window clicks**:
   - Finds topmost window `v = hit(r, c)`. Records `wasHot` (`W[len(W)-1].n == v.n`), then calls `focus(v)`.
   - Title bar (`r == v.r`):
     - If `wasHot && v.w >= 12` and `c in [v.c+2 .. v.c+4]` (`[■]`): confirms and closes window.
     - Else if `wasHot && v.w >= 12` and `c in [v.c+v.w-5 .. v.c+v.w-3]` (`[↑]`/`[↕]`): calls `zoomx(v)`.
     - Else if `!v.zm`: starts `"move"` drag.
   - Borders (`r == v.r+v.h-1 || c == v.c || c == v.c+v.w-1`, including bottom corner grips `c <= v.c+1` and `c >= v.c+v.w-2`): clears `v.zm = false` and starts `"size"` drag (allowing direct resize even from a zoomed window).

---

## 8. Keyboard Controls & Command Mode

### Global Function Keys (`fkMap`, no prefix)
`F1` `help` | `F2` `new` | `F3` `prev` | `F4` `next` | `F5` `list` | `F6` `rename` | `F7` `copy` | `F8` `paste` | `F9` `tile` | `F10` `menu` | `F11` `zoom` | `F12` `detach`.

### `Ctrl-A` Prefix Map (`pkMap`)
- **Windows**: `c`/`C-c` new, `n`/`C-n`/`Space`/`Tab` next, `p`/`C-p`/`BS` prev, `C-a` last used (`other`), `0`–`9` select window `0..9`, `"`/`w`/`C-w` list, `A` rename, `k`/`C-k` kill.
- **Layout**: `S` stacked tile, `|` side-by-side tile, `T` grid tile, `Z` zoom, `m` keyboard move/size.
- **Copy / Screen**: `[`/`Esc` copy mode, `]` paste, `h` hardcopy, `l`/`C-l` redraw, `C` clear (sends `Ctrl-L` to PTY), `M` toggle monitor.
- **Session / Misc**: `d`/`C-d` detach, `Q`/`\` quit, `:` command prompt, `i` window info, `?` help, `v` about, `a` send literal `Ctrl-A`.
- **Passthrough**: any unmapped key after `Ctrl-A` (including `F1`–`F12`) is forwarded via `ptyKey` to the focused window's PTY.

### `:` Command Line (`runcmd` / `cmMap`)
- Parameterized commands: `screen [cmd]`, `title <text>`, `select <n>`, `hardcopy <file>`.
- Aliased actions (`cmMap`): `detach`, `quit`, `kill`, `next`, `prev`, `other`, `windows`→`list`, `select`→`list` (when no arg), `split`→`tileh`, `tile`, `cascade`, `zoom`, `copy`, `paste`, `redisplay`→`redraw`, `monitor`, `help`, `info`, `clear`, `version`→`about`, `hardcopy` (prompts if no arg), `move`.

---

## 9. Copy Mode, Paste & Hardcopy

### Copy Mode (`copymode(v)`)
- Resets `v.off = 0` and snapshots `ptyText(v.id)` (up to `sbMax = 2000` scrollback lines + current grid).
- Initial cursor starts at child VT cursor `(cy, cx)`.
- Rendering: window interior shows scrollback/screen text in `bold yellow on_blue`, active selection in `blue on_c7`, copy cursor in `black on_green`.
- Navigation: `Arrows` / `h,j,k,l`, `PgUp`/`Ctrl-B`, `PgDn`/`Ctrl-F`, `Home`/`0`, `End`/`$`, `g` (top), `G` (bottom), `wheelup`/`wheeldown` (`±3` lines).
- Search: `/` opens `ask("Search", "Find text going down:", SS)` and searches forward wrapping around; `n` repeats last query `SS`.
- Selection & Copy:
  - Keyboard: `Space` or `Enter` sets anchor `(mkR, mkC)`; second `Space` or `Enter` copies inclusive character span across lines (`seltext`) into session paste buffer `PB` and exits.
  - Mouse: `click` sets anchor, `drag` previews selection, `release` (when cursor moved from anchor) copies to `PB` and exits; clicking outside window interior cancels.
  - Cancel: `Esc`, `q`, `eof`.

### Paste & Hardcopy
- **Paste (`F8` / `C-a ]`)**: writes `PB` to the focused PTY (`ptyPut`). If empty, shows `"Paste buffer is empty: copy first (F7)"`.
- **Hardcopy (`C-a h` / `:hardcopy [file]`)**: writes `strings.Join(ptyText(id), "\n")` to file (default prompt `hardcopy.<n>`, mode `0644`).

---

## 10. Embedded Terminal Emulator (`vt`), PTY & Double-Buffered Renderer

### VT100 / `xterm-256color` Capabilities (`src/vt.go`)
- Advertises `TERM=xterm-256color` to children (`ptyOpen`).
- **Scrollback**: `sbMax = 2000` lines (trimmed in batches when `len(sb) > sbMax + 200`); cleared by `CSI 3 J`.
- **Modes & Charsets**:
  - UTF-8 multi-byte decoding (`v.u`), pending-wrap (`pend`) + autowrap (`?7h`/`?7l`).
  - Alternate screen (`?47`, `?1047`, `?1049` with `DECSC`/`DECRC` save/restore).
  - Application cursor keys (`?1`), origin mode (`?6`), cursor visibility (`?25`), insert mode (`CSI 4 h`).
  - DEC Special Graphics line drawing (`ESC ( 0`, `ESC ) 0`, `SO`/`SI`) mapped to Unicode box runes (`lineDraw`).
  - Scroll margins (`CSI t;b r`), `IND` (`ESC D`), `NEL` (`ESC E`), `RI` (`ESC M`), `HTS` (`ESC H`), `TBC` (`CSI g`), `RIS` (`ESC c`).
  - Line/character editing: `ICH` (`@`), `DCH` (`P`), `ECH` (`X`), `IL` (`L`), `DL` (`M`), `SU` (`S`), `SD` (`T`), `REP` (`b`).
  - Queries: `DSR` (`CSI 5 n` → `\x1b[0n`, `CSI 6 n` → `\x1b[r;cR`), `DA` (`CSI c` → `\x1b[?1;2c`, `CSI > c` → `\x1b[>0;0;0c`).
  - Titles: `OSC 0;<title>` and `OSC 2;<title>` terminated by `BEL` or `ST` (`ESC \`).
- **SGR Color & Attributes**: `bold` (1), `dim` (2), `italic` (4), `underline` (8), `reverse` (16); 16 standard/bright colors (`30–37`, `40–47`, `90–97`, `100–107`), 256-color (`38;5;n`, `48;5;n`), and 24-bit RGB (`38;2;r;g;b`, `48;2;r;g;b`) quantized to the 6×6×6 color cube (`rgb256`).

### PTY & Key Pipeline (`src/pty.go`, `src/pty_linux.go`, `src/pty_darwin.go`, `src/term.go`)
- **PTY Allocation**: pure Go `/dev/ptmx` + `ioctl`:
  - Linux: `TIOCGPTN` + `TIOCSPTLCK` → `/dev/pts/%d`.
  - macOS: `TIOCPTYGRANT` + `TIOCPTYUNLK` + `TIOCPTYGNAME`.
- **Child Process**: spawns `$SHELL` (fallback `/bin/sh`) or `/bin/sh -c <cmd>` with `Setsid: true`, `Setctty: true`, stripping `SCREENY_DAEMON`, `TOK_DAEMON`, and `TERM`, setting `TERM=xterm-256color`.
- **Key Input Pipeline**: `decode` parses raw ANSI/UTF-8 and Kitty CSI-u reports into normalized key names (`ctrl-*`, `alt-*`, `shift-*`, `f1`–`f12`, `pgup`/`pgdn`, etc.) → `keyToBytes` encodes back to VT bytes respecting `appc`. Normal key writes in `sendkey` pause `4 ms` to coalesce immediate child echo before the next render.
- **Double-Buffered Flush (`term.go`)**: compares `back` vs `front` cell-by-cell (`cell{r rune, s uint32}`), emitting minimal `\x1b[r;cH` jumps and SGR style resets. Main loop renders at ~`50 Hz` (`20 ms` `inkey` poll) when active or on PTY/input activity, plus a `1000 ms` periodic redraw for the clock.

---

## 11. CLI & Session Persistence (`src/main.go`, `src/session.go`)

### CLI Interface
| Invocation | Behavior |
|---|---|
| `screeny [-S name] [cmd ...]` | Start a new attached session (`main`, `main2`, ... if `-S` omitted). |
| `screeny -dm [-S name] [cmd ...]` | Start a detached background session (`-d`, `-m` are aliases for `-dm`). |
| `screeny -n [cmd ...]` | Run directly in current terminal without creating a daemon/socket (`F12` detach disabled). |
| `screeny -ls` / `-list` | List live sessions as `  <name>  (Attached|Detached)` (prunes dead sockets). |
| `screeny -r [name]` | Reattach to `name` (auto-selects if exactly 1 session exists; evicts existing attached client). `-x`, `-dr`, `-D` behave identically. |
| `screeny -R [name]` | Same as `-r`, or starts a new session if none exists. |
| `screeny -v` | Print `screeny 1.1 (go)`. |
| `screeny -h` / `--help` | Print CLI usage summary. |

### Unix Socket Daemon Protocol (`session.go`)
- **Session names**: validated against `^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`.
- **Directory**: `$SCREENY_SESSION_DIR`, else `/tmp/screeny-<uid>` (`0700`). Files: `<name>.sock` and `<name>.log` (`0600`).
- **Daemon spawn**: re-execs `os.Executable()` with `SCREENY_DAEMON=<name>` and `Setsid: true`, polling `status` up to `5 s` (`100 × 50 ms`).
- **Wire protocol**:
  - `status\n` → `<attached|detached> <pid>\n`
  - `quit\n` → `ok\n` (pushes `"quit"` → `handleKey` sets `eof` so the daemon exits cleanly via `sessCleanup()` and `ptyReset()`).
  - `attach <rows> <cols>\n` → single-client takeover (drops prior client with `leaveSeq + "[detached: attached from another terminal]\r\n"`), pushes `"attach"` event to trigger full repaint.
  - Attached client → daemon framed packets (`[type:1B][len:2B BE][payload]`):
    - `'k'`: raw stdin bytes forwarded to `swapR`.
    - `'z'`: 4-byte `[rows:u16 BE][cols:u16 BE]` triggering `"resize"` → `relayout()`.
  - Daemon → client: raw VT output stream via `swapW` (`2 s` write deadline).
- **Detached operation**: when `sessOff() == true`, `runEventLoop` skips `draw()`/`flush()` and polls `inkey(250)` while still calling `pumpall()`.

---

## 12. Known Baseline Constraints & Natural Extension Points

The following characteristics of `v1.1` represent intentional baseline boundaries and clean targets for future enhancements:

1. **Right-click (`rclick`)**: Decoded in `term.go` and passed to `mouse(k)`, but currently treated identically to `click` (ready for context menus).
2. **Window numbers `>= 10`**: `Ctrl-A 0..9` only addresses windows `0`–`9`; higher numbers use `F5`, tab clicks, or `:select N`.
3. **Clipboard integration**: Copy/paste uses the in-session `PB` buffer only (no OSC 52 or OS clipboard integration yet).
4. **Mouse passthrough to child apps**: `screeny` intercepts all mouse events at the window-manager level; wheel events over alternate-screen apps synthesize 3 `up`/`down` arrow keys.
5. **Single attached client**: `sess.conn` replaces any existing attached client rather than multiplexing simultaneous viewers (`-x`).
6. **Single-width cell model**: `vt` and `term` treat 1 Unicode rune = 1 column (East Asian wide / combining glyphs are not special-cased).
7. **Static theme & bindings**: Colors, menu definitions, and keymaps are compile-time globals in `src/ui.go`.
8. **Dialog text input (`ask`)**: Does not yet support mouse cursor positioning inside the input box or pasting `PB`.
9. **Scrollback preservation on resize**: `vt.resize` pushes overflow top rows to scrollback on shrink, without full line re-wrapping (`reflow`).
