# screeny

`screeny` is a cross-platform graphical version of the Linux terminal screen command based on the Borland C interface. This command was developed with the assistance of Google Antigravity, written using Go via JetBrains GoLand and the Air AI Agent. 

This version of screen is for those that find remembering all the shortcut keys a hassle and prefer to more user-friendly interface that offers mouse support, menus, and easy to use windowing system.  

![img.png](img.png)

## Install

### Quick Install with `curl` (Linux, Raspberry Pi, macOS)

Run `screeny.sh` to automatically detect your OS and CPU architecture (`amd64`, `arm64`, `armv7l`, `armv6l`), download the matching release archive (or fall back to building from source if Go is installed), verify its SHA-256 checksum, and install `screeny`:

```sh
curl -fsSL https://raw.githubusercontent.com/dlevinson5/screeny/main/screeny.sh | sh
```

Install to a user directory without `sudo` (e.g. `~/.local/bin`):

```sh
curl -fsSL https://raw.githubusercontent.com/dlevinson5/screeny/main/screeny.sh | sh -s -- --prefix ~/.local/bin
```

Install a specific tag or force building from source:

```sh
curl -fsSL https://raw.githubusercontent.com/dlevinson5/screeny/main/screeny.sh | sh -s -- --version v1.0.0
curl -fsSL https://raw.githubusercontent.com/dlevinson5/screeny/main/screeny.sh | sh -s -- --source
```

You can also run the script directly from a local clone:

```sh
./screeny.sh --help
```

## Building from Source

Requires **Go 1.21+** (no C compiler or external Go modules required).

### Native Build & Tests

```sh
# Build ./bin/screeny
make build
# or directly with go:
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/screeny ./src

# Run vet and tests
make test
# or:
go vet ./src/... && go test -v ./src/...

# Install to /usr/local/bin/screeny
sudo make install
```

### Cross-Compiling

Because `screeny` is written in pure Go (`CGO_ENABLED=0`) with zero external dependencies and native Go PTY backends (`src/pty_linux.go` and `src/pty_darwin.go`), you can cross-compile static binaries from any Go 1.21+ host (macOS, Linux, or Windows) without a C cross-compiler or target SDK.

#### Supported Targets

| Platform | CPU / Notes | `GOOS` | `GOARCH` | `GOARM` | Release Archive |
|---|---|---|---|---|---|
| **Raspberry Pi** (64-bit OS) | Pi 3 / 4 / 5 / Zero 2 W (`aarch64`) | `linux` | `arm64` | — | `screeny_linux_arm64.tar.gz` |
| **Raspberry Pi** (32-bit ARMv7) | Pi 2 / 3 / 4 (`armv7l`) | `linux` | `arm` | `7` | `screeny_linux_armv7.tar.gz` |
| **Raspberry Pi** (32-bit ARMv6) | Pi 1 / Zero / Zero W (`armv6l`) | `linux` | `arm` | `6` | `screeny_linux_armv6.tar.gz` |
| **Linux** (64-bit x86) | `x86_64` / `amd64` | `linux` | `amd64` | — | `screeny_linux_amd64.tar.gz` |
| **Linux** (64-bit ARM) | `aarch64` / `arm64` | `linux` | `arm64` | — | `screeny_linux_arm64.tar.gz` |
| **macOS / OS X** (Apple Silicon) | M1 / M2 / M3 / M4 (`arm64`) | `darwin` | `arm64` | — | `screeny_darwin_arm64.tar.gz` |
| **macOS / OS X** (Intel) | `x86_64` (`amd64`) | `darwin` | `amd64` | — | `screeny_darwin_amd64.tar.gz` |

#### Raspberry Pi

Check `uname -m` on the Raspberry Pi if you are unsure whether it runs a 64-bit (`aarch64`) or 32-bit (`armv7l` / `armv6l`) OS:

```sh
# Raspberry Pi 3 / 4 / 5 / Zero 2 W (64-bit Raspberry Pi OS)
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o bin/screeny-rpi64 ./src

# Raspberry Pi 2 / 3 / 4 (32-bit Raspberry Pi OS)
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags="-s -w" -o bin/screeny-rpi-armv7 ./src

# Raspberry Pi 1 / Zero / Zero W (32-bit ARMv6)
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 go build -trimpath -ldflags="-s -w" -o bin/screeny-rpi-armv6 ./src
```

#### Linux

`CGO_ENABLED=0` produces a statically linked ELF binary with no `glibc` or `musl` runtime dependency, so the resulting binary runs across Debian, Ubuntu, Fedora, Arch, Alpine, and other Linux distributions:

```sh
# Linux x86_64 (amd64)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/screeny-linux-amd64 ./src

# Linux ARM64 (aarch64)
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o bin/screeny-linux-arm64 ./src
```

#### macOS (OS X)

You can cross-compile for Apple Silicon or Intel Macs from Linux, another Mac, or Windows:

```sh
# macOS / OS X Apple Silicon (arm64)
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o bin/screeny-darwin-arm64 ./src

# macOS / OS X Intel (x86_64 / amd64)
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/screeny-darwin-amd64 ./src
```

On a macOS host with Xcode Command Line Tools installed, you can also combine both into a single universal binary using `lipo`:

```sh
lipo -create -output bin/screeny-darwin-universal \
  bin/screeny-darwin-amd64 \
  bin/screeny-darwin-arm64
```

#### Build All Release Archives

To cross-compile all six Linux, Raspberry Pi, and macOS release tarballs plus `checksums.txt` into `dist/`:

```sh
make cross
```

#### Deploying a Cross-Compiled Binary

Copy the target binary to the destination machine and install it into `PATH`:

```sh
scp bin/screeny-linux-amd64 user@target-host:/tmp/screeny
ssh user@target-host 'sudo install -m 0755 /tmp/screeny /usr/local/bin/screeny && rm /tmp/screeny'
```

## Usage

| Command | Description |
|---|---|
| `screeny` | Start a new attached session (`main`, `main2`, ...) with one shell window |
| `screeny vim notes.txt` | Start a new session whose first window runs the given command |
| `screeny -S work` | Name the session `work` |
| `screeny -dm [command]` | Start a detached session in the background |
| `screeny -ls` | List active sessions (`Attached` or `Detached`) |
| `screeny -r [name]` | Reattach to a session (`-R` reattaches or starts one). Takes over if attached elsewhere |
| `screeny -n [command]` | Run in the current terminal without creating a detachable session |
| `screeny -v` | Print version (`screeny 1.0 (go)`) |
| `screeny -h` | Print CLI usage |

### Mouse Controls

- **Click a window**: focus and raise it.
- **Drag a title bar**: move the window (when unzoomed).
- **Drag left, right, or bottom edge / `└─` / `─┘` grips**: resize the window.
- **`[■]` / `[↑]` / `[↕]`**: close (with confirmation) or zoom/restore the focused window.
- **Mouse wheel**: scroll back through window history (or send Up/Down arrows inside alternate-screen apps).
- **Top menu bar / bottom tabs / status line**: click to open menus, switch windows, or trigger function-key actions.

### Keyboard Controls

- **Function keys**: `F1` Help, `F2` New window, `F3` Previous, `F4` Next, `F5` Window list, `F6` Rename, `F7` Scrollback & copy, `F8` Paste, `F9` Tile grid, `F10` Menu, `F11` Zoom/restore, `F12` Detach.
- **Classic `Ctrl-A` prefix**:
  - `c` new, `n` / `p` next / previous, `0`-`9` select window, `Ctrl-A` last used window, `"` or `w` window list
  - `A` rename, `k` kill window, `d` detach, `Q` or `\` quit session
  - `[` copy mode, `]` paste, `h` save screen (`hardcopy`), `l` redraw, `M` toggle background output monitor
  - `S` stack tile, `|` side-by-side tile, `T` grid tile, `Z` zoom, `m` keyboard move/resize, `i` window info
  - `:` command line (`screen [cmd]`, `title <text>`, `select <n>`, `hardcopy <file>`, `cascade`, `tile`, `detach`, `quit`, ...)
  - `a` sends a literal `Ctrl-A`; `Ctrl-A` followed by an F-key forwards that F-key to the child program.

## License

This software is free and dedicated to the public domain, released under the **MIT License**:

```text
MIT License

Copyright (c) 2026 David Levinson

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
