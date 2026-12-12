# AGENTS.md

Guidance for coding agents working in the `screeny` repository.

## Skills & Workflow

- **Use the `superpowers` skill**: When the `superpowers` skill is available in your environment, consult and follow it before designing, planning, implementing, debugging, or verifying changes (e.g., brainstorming against `docs/SPEC.md`, writing implementation plans, test-driven development, systematic debugging, and pre-completion verification).

## Project Overview

`screeny` is a Borland C++ / Turbo Vision 2.0 style graphical terminal multiplexer written in **pure Go** (`Go 1.21+`, `CGO_ENABLED=0`) with **zero external dependencies**. It embeds its own VT100/`xterm-256color` terminal emulator, native Linux/macOS PTY allocation, double-buffered cell renderer with 256-color drop-shadow shading, full mouse support, and detachable Unix-socket background sessions.

## Repository Layout

| Path | Responsibility |
|---|---|
| `src/main.go` | CLI argument parsing (`-h`, `-v`, `-ls`, `-r`/`-R`, `-S`, `-dm`, `-n`), daemon launch/attach dispatch, top-level panic-based exit (`exitErr`) and terminal/session cleanup. |
| `src/ui.go` | Window manager (`W`), Turbo Vision chrome (top menu bar, desktop stipple, bottom tab strip, F-key status bar), dropdown menus (`domenu`), modal dialogs (`ask`, `yn`, `pick`, `note`), copy mode (`copymode`), keyboard move/resize (`kmove`), mouse hit-testing/drag (`mouse`), action dispatch (`act`), `Ctrl-A` prefix & `:` command mode, main event loop (`runEventLoop`). |
| `src/term.go` | Double-buffered terminal framebuffer (`front`/`back` cell grids), SGR style interning (`style`), 256-color RGB darkening/shadowing (`shadeStyle`, `shadeRect`), raw TTY setup (`tty`, `stty`, `SIGWINCH`), SGR mouse & ANSI key decoding (`decode`, `escKey`, `inkey`). |
| `src/vt.go` | Built-in VT100/`xterm-256color` emulator (`vt`), scrollback (`sbMax = 2000`), alternate screen (`?47`/`?1047`/`?1049`), DEC line-drawing charsets, SGR 16/256/24-bit color quantization, OSC `0`/`2` titles. |
| `src/pty.go` | PTY lifecycle (`ptyOpen`, `ptyPump`, `ptyPut`, `ptyKey`, `ptyKill`, `ptyReset`), `ioctl` wrapper, key-to-ANSI translation (`keyToBytes`), framebuffer blitting (`ptyShow`). |
| `src/pty_linux.go` | Linux PTY allocation (`/dev/ptmx`, `TIOCGPTN`, `TIOCSPTLCK`, `/dev/pts/N`). |
| `src/pty_darwin.go` | macOS PTY allocation (`/dev/ptmx`, `TIOCPTYGRANT`, `TIOCPTYUNLK`, `TIOCPTYGNAME`). |
| `src/session.go` | Background session daemon (`SCREENY_DAEMON`), Unix domain socket IPC (`<sessDir>/<name>.sock`), `k`/`z` binary packet framing, `swapW`/`swapR` I/O redirection, detach/reattach takeover. |
| `src/util.go` | UTF-8 rune-safe string utilities (`runeLen`, `runeAt`, `runeSlice`, `runePad`, `runeIdx`). |
| `src/screeny_test.go` | Unit and integration tests covering rune helpers, VT emulation, key encoding, shading, mouse drag parsing, PTY I/O, Unix socket sessions, CLI flags, detached binary lifecycle, and UI rendering. |
| `docs/SPEC.md` | Reverse-engineered baseline behavioral and UI specification for `screeny`. |
| `Makefile` | Build, `go vet` + `go test`, install, and 6-target cross-compilation (`make cross`). |
| `screeny.sh` | Curl-friendly installer script (downloads release tarballs + verifies SHA-256, or builds from source). |
| `.github/workflows/release.yml` | Tag-triggered (`v*`) GitHub Actions release pipeline running tests and `make cross`. |

## Build, Test, and Verification Commands

```sh
# Vet and run all tests (run this after every change)
make test
# Equivalent:
go vet ./src && go test -v ./src

# Build local static binary to ./bin/screeny
make build

# Cross-compile all 6 Linux/macOS targets into ./dist/ with checksums.txt
make cross

# Clean build and dist artifacts
make clean
```

Run a quick check across both target OSes when modifying `src/pty*.go` or `syscall` usage:
```sh
GOOS=linux GOARCH=amd64 go vet ./src
GOOS=darwin GOARCH=arm64 go vet ./src
```

## GitHub Change Commits

- When preparing a GitHub change and no commit description is provided, use `Update screeny (build <number>)` as the default commit subject, replacing `<number>` with the build number shown in About.
- The About build number is source-controlled in `src/ui.go`, starts at `1000`, and increments by exactly `1` for each GitHub-bound change commit. Do not increment it for local builds, tests, or cross-compilation of the same source; all artifacts from a source revision share its build number.
- Keep each new feature or change on a separate GitFlow-style branch. Use `<type>/YYYY-MM-DD/<description>` with the current local date (date only, no time), for example `feature/2026-12-12/add-session-search`; use the appropriate GitFlow type such as `feature`, `release`, or `hotfix`.
- Before creating a branch for a new feature, ask the user for approval and wait for confirmation. Do not create a branch without authorization.
- When asked to push changes and no PR details are supplied, use a concise PR title describing the change (for example, `Add session search`) and a description with a `Summary` of the user-visible changes plus a `Verification` section listing the checks actually run and their results. Explicitly note checks not run; never claim unverified results.
- Do not commit or push unless explicitly requested.

## Architectural Conventions & Invariants

1. **Zero Dependencies & Pure Go (`CGO_ENABLED=0`)**:
   - Do not add external Go module dependencies (`go.mod` must remain dependency-free) or `cgo` code unless explicitly requested.
   - Keep OS-specific `ioctl`/PTY logic isolated in `src/pty_linux.go` and `src/pty_darwin.go` using Go OS filename suffixes.

2. **Package & Global State Discipline**:
   - All Go source files live directly under `src/` in `package main`.
   - Tests run in-process against package globals using `resetTerm()`, `ptyReset()`, and `resetUI()` and swap `in`/`out` (`src/screeny_test.go`). Any new package-level state in `term.go`, `pty.go`, `ui.go`, or `session.go` **must** be reset in the corresponding `reset*` helper so tests stay deterministic and isolated.

3. **Concurrency Model**:
   - `runEventLoop()` and all UI/VT mutation (`pumpall`, `draw`, `flush`, `mouse`, `act`, `domenu`, etc.) execute on a single main goroutine.
   - Background goroutines only handle: (a) reading from PTY master fd into `ptyS.buf` under `ptyS.mu`, (b) reading stdin into `keys` (`want()`), (c) signal forwarding (`SIGWINCH`, `SIGTERM`, `SIGHUP`), and (d) session socket accept/read loops (`sess.mu` + `ss.kin` channel).
   - Never mutate `back`, `front`, `W`, or `vt` fields directly from background goroutines.

4. **Screen & Rendering Rules**:
   - Screen dimensions are 0-indexed `(r, c)` within `rows × cols`.
   - Reserved chrome rows: row `0` = menu bar; rows `1 .. rows-3` (`hh = rows - 3`) = window desktop; row `rows-2` = tab strip; row `rows-1` = status / F-key bar.
   - All rendering writes into the `back` cell grid (`putText`, `fillRect`, `drawBox`, `shadeRect`, `ptyShow`) and commits diffs via `flush()`. Never write raw ANSI escape sequences directly to `out` during UI drawing.
   - All UI styles must go through `style(...)` interning so `shadeStyle(...)` can look up `styleMeta` and apply 256-color RGB darkening for drop shadows.
   - Use `util.go` rune helpers (`runeLen`, `runeAt`, `runeSlice`, `runePad`, `runeIdx`) for all column math and string truncation—never `len(s)` or byte slicing on display strings.

5. **Terminal & Session Hygiene**:
   - `runCLI` relies on `exitErr` panic recovery to guarantee `tty(false)`, `sessCleanup()`, and `ptyReset()` run on exit. Use `panic(exitErr(code))` (never `os.Exit`) inside `runEventLoop` / `act` / `closewin` so cleanup runs and in-process tests can intercept the exit code.
   - Note that `TestScreenyUI` and `TestDetachedBinaryLifecycle` require PTY support (`needPty`); in sandboxed environments without `/dev/ptmx`, PTY tests skip cleanly.

6. **Spec Synchronization**:
   - `docs/SPEC.md` is the baseline specification for `screeny`. Whenever you add or modify CLI flags, menus, keybindings, mouse interactions, windowing/layout rules, visual styles, or session IPC behavior, update `docs/SPEC.md` in the same change.
