package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type chunkReader struct {
	c     []string
	delay time.Duration
}

func (r *chunkReader) Read(p []byte) (int, error) {
	for len(r.c) > 0 {
		c := r.c[0]
		r.c = r.c[1:]
		if c != "" {
			if r.delay > 0 {
				time.Sleep(r.delay)
			}
			return copy(p, c), nil
		}
	}
	return 0, io.EOF
}

func runScreeny(t *testing.T, keysIn string, args ...string) (string, int) {
	return runScreenyDelayed(t, 0, keysIn, args...)
}

func runScreenyDelayed(t *testing.T, delay time.Duration, keysIn string, args ...string) (string, int) {
	t.Helper()
	resetTerm()
	ptyReset()
	resetUI()
	var b bytes.Buffer
	oi, oo := in, out
	in, out = &chunkReader{c: strings.Split(keysIn, "\x00"), delay: delay}, &b
	defer func() {
		in, out = oi, oo
	}()
	code := runCLI(args)
	return strings.TrimRight(b.String(), "\n"), code
}

func scr(r int) string {
	ensure()
	var b strings.Builder
	for c := 0; c < cols; c++ {
		b.WriteRune(back[r*cols+c].r)
	}
	return strings.TrimRight(b.String(), " ")
}

func vtRows(v *vt) []string {
	return v.text()[len(v.sb):]
}

func needPty(t *testing.T) {
	t.Helper()
	m, s, err := openPty()
	if err != nil {
		t.Skip("no pty here:", err)
	}
	m.Close()
	s.Close()
}

func TestRuneHelpers(t *testing.T) {
	if runeLen("héllo") != 5 {
		t.Fatalf("runeLen: %d", runeLen("héllo"))
	}
	if runeAt("héllo", 1) != "é" || runeAt("héllo", -1) != "o" {
		t.Fatalf("runeAt failed")
	}
	if got := runeSlice("héllo", 1, -1); got != "éll" {
		t.Fatalf("runeSlice: %q", got)
	}
	if got := runePad("ab", -4); got != "  ab" {
		t.Fatalf("runePad: %q", got)
	}
	if got := runeIdx("héllo", "ll"); got != 2 {
		t.Fatalf("runeIdx: %d", got)
	}
}

func TestVT(t *testing.T) {
	var re []string
	v := newVT(5, 20, func(s string) { re = append(re, s) })
	v.feed([]byte("hello\r\nworld"))
	if r := vtRows(v); r[0] != "hello" || r[1] != "world" {
		t.Errorf("text %q", r)
	}
	v.feed([]byte("\x1b[2J\x1b[3;5Hx\x1b[1;1H\x1b[31;1mR\x1b[0mn\x1b[38;5;200mC\x1b[38;2;255;0;0mD\x1b[m"))
	if r := vtRows(v); r[2] != "    x" || r[0] != "RnCD" {
		t.Errorf("cup %q", r)
	}
	if c := v.g[0][0]; c.fg != 1 || c.a != 1 || v.g[0][1].fg != -1 || v.g[0][2].fg != 200 || v.g[0][3].fg != 196 {
		t.Errorf("colors %+v", v.g[0][:4])
	}
	v.feed([]byte("\x1b[2J\x1b[H"))
	for i := 1; i <= 7; i++ {
		v.feed([]byte(fmt.Sprintf("L%d\r\n", i)))
	}
	if len(v.sb) != 3 || v.sb[0][0].r != 'L' || v.sb[0][1].r != '1' {
		t.Errorf("history %d %q", len(v.sb), v.text()[:4])
	}
	v.feed([]byte("\x1b[2J\x1b[2;4r\x1b[4;1Ha\r\nb\r\nc"))
	if r := vtRows(v); r[1] != "a" || r[2] != "b" || r[3] != "c" || r[0] != "" {
		t.Errorf("region %q", r)
	}
	v.feed([]byte("\x1b[r\x1b[2J\x1b[Hmain\x1b[?1049h\x1b[Halt\x1b[?1049l"))
	if r := vtRows(v); r[0] != "main" || v.alt {
		t.Errorf("alt screen %q", r)
	}
	v.feed([]byte("\x1b[5;3H\x1b[6n"))
	if len(re) != 1 || re[0] != "\x1b[5;3R" {
		t.Errorf("dsr %q", re)
	}
	v.feed([]byte("\x1b[2J\x1b[H\x1b(0lqk\x1b(B\xc3"))
	v.feed([]byte("\xa9\x1b]0;my title\x07"))
	if r := vtRows(v); r[0] != "┌─┐é" || v.title != "my title" {
		t.Errorf("charset/utf8/title %q %q", r[0], v.title)
	}
	v.feed([]byte("\x1b[2J\x1b[H" + strings.Repeat("x", 25) + "\x1b[1;3H\x1b[2@\x1b[P"))
	if r := vtRows(v); r[0] != "xx xxxxxxxxxxxxxxxx" || r[1] != "xxxxx" {
		t.Errorf("wrap/ich/dch %q", r[:2])
	}
	v.feed([]byte("\x1b[2J\x1b[Ha\r\nb\r\nc\x1b[2;1H\x1b[L\x1b[M\x1b[M"))
	if r := vtRows(v); r[0] != "a" || r[1] != "c" {
		t.Errorf("il/dl %q", r)
	}
	v.feed([]byte("\x1b[2J\x1b[H1\r\n2\r\n3\r\n4\r\n5"))
	v.resize(3, 10)
	if r := vtRows(v); len(r) != 3 || r[2] != "5" || v.cy != 2 {
		t.Errorf("resize %q cy=%d", r, v.cy)
	}
}

func TestKeyBytes(t *testing.T) {
	for _, c := range []struct {
		k, want string
		app     bool
	}{
		{"up", "\x1b[A", false},
		{"up", "\x1bOA", true},
		{"ctrl-c", "\x03", false},
		{"alt-x", "\x1bx", false},
		{"ctrl-right", "\x1b[1;5C", false},
		{"f5", "\x1b[15~", false},
		{"é", "é", false},
		{"enter", "\r", false},
		{"click", "", false},
		{"shift-tab", "\x1b[Z", false},
		{"home", "\x1b[H", false},
	} {
		if got := keyToBytes(c.k, c.app); got != c.want {
			t.Errorf("%s: %q want %q", c.k, got, c.want)
		}
	}
}

func TestShadeAndScreen(t *testing.T) {
	resetTerm()
	putText(0, 0, "░░░░", style("blue on_c7"))
	putText(1, 0, "ABCD", style("rev"))
	shadeRect(0, 1, 2, 2, 0.5)
	shadeRect(0, 3, 1, 1, 0)
	shadeRect(-1, 78, 3, 5, 0.5)
	if scr(0) != "░░░░" || scr(1) != "ABCD" {
		t.Fatalf("shade altered text: %q %q", scr(0), scr(1))
	}
}

func TestDragKeys(t *testing.T) {
	resetTerm()
	var b bytes.Buffer
	oi, oo := in, out
	in, out = &chunkReader{c: strings.Split("\x1b[<0;5;3M\x00\x1b[<32;6;3M\x00\x1b[<0;6;3m\x00\x1b[<2;7;4M", "\x00")}, &b
	defer func() { in, out = oi, oo }()
	tty(true)
	setDrag(true)
	var got []string
	for i := 0; i < 4; i++ {
		k, ok := inkey(500)
		if !ok {
			t.Fatal("timeout reading mouse event")
		}
		got = append(got, fmt.Sprintf("%s %d %d", k, mouseR, mouseC))
	}
	want := []string{"click 2 4", "drag 2 5", "release 2 5", "rclick 3 6"}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("drag[%d] = %q, want %q", i, got[i], w)
		}
	}
}

func TestPty(t *testing.T) {
	needPty(t)
	t.Setenv("SHELL", "/bin/sh")
	ptyReset()
	resetTerm()
	id, err := ptyOpen(4, 20, "echo hi; cat")
	if err != nil {
		t.Fatal(err)
	}
	defer ptyKill(id)
	for i := 0; i < 100; i++ {
		ptyPump(id)
		if tx := ptyText(id); len(tx) > 0 && tx[0] == "hi" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := ptyPut(id, "xy\r"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		ptyPump(id)
		if tx := ptyText(id); len(tx) > 2 && tx[2] == "xy" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	ptyKey(id, "ctrl-d")
	alive := true
	for i := 0; i < 100; i++ {
		_, alive = ptyPump(id)
		if !alive {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	info := ptyGetInfo(id)
	joined := strings.Join(ptyText(id), "|")
	if !strings.Contains(joined, "hi|xy|xy|") || info.rows != 4 || info.cols != 20 || alive {
		t.Errorf("pty: %q info=%+v alive=%v", joined, info, alive)
	}
	ptySize(id, 6, 30)
	if info2 := ptyGetInfo(id); info2.cols != 30 {
		t.Errorf("resize cols=%d", info2.cols)
	}
}

func TestSession(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "screeny-test")
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("SCREENY_SESSION_DIR", dir)
	t.Setenv("SCREENY_DAEMON", "s1")
	resetTerm()
	oi, oo := in, out
	defer func() { in, out, ss = oi, oo, nil }()
	r, err := sessNew("s1", true)
	if err != nil || r != "daemon" {
		t.Fatalf("sessNew %q %v", r, err)
	}
	defer sessCleanup()
	l := sessList()
	if len(l) != 1 || l[0].attached {
		t.Errorf("list %+v", l)
	}
	if !ss.away() {
		t.Error("should start detached")
	}
	c, err := net.Dial("unix", sessPath("s1"))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(c, "attach 10 40\n")
	if k := <-keys; k != "attach" {
		t.Fatalf("key %q", k)
	}
	if k := handleKey("attach"); k != "resize" || rows != 10 || cols != 40 {
		t.Errorf("attach %q %dx%d", k, cols, rows)
	}
	c.Write([]byte{'k', 0, 2, 'h', 'i'})
	b := make([]byte, 16)
	n, _ := in.Read(b)
	if string(b[:n]) != "hi" {
		t.Errorf("keys %q", b[:n])
	}
	c.Write([]byte{'z', 0, 4, 0, 7, 0, 55})
	if k := <-keys; k != "resize" {
		t.Fatalf("key %q", k)
	}
	updateSize()
	if rows != 7 || cols != 55 {
		t.Errorf("size %dx%d", cols, rows)
	}
	if ss.away() || sessOff() {
		t.Error("should be attached")
	}
	io.WriteString(out, "to-client")
	got := make([]byte, 0, 64)
	for !strings.Contains(string(got), "to-client") {
		n, err := c.Read(b)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, b[:n]...)
	}
	sessDetach()
	rest, _ := io.ReadAll(c)
	if !strings.Contains(string(rest), "[detached from s1]") || !ss.away() {
		t.Errorf("detach %q", rest)
	}
}

func TestCLI(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SCREENY_SESSION_DIR", dir)

	got, code := runScreeny(t, "", "-h")
	if code != 0 || !strings.Contains(got, "usage: screeny") {
		t.Errorf("-h: code=%d %q", code, got)
	}
	got, code = runScreeny(t, "", "-v")
	if code != 0 || !strings.Contains(got, "screeny 1.0 (go)") {
		t.Errorf("-v: code=%d %q", code, got)
	}
	got, code = runScreeny(t, "", "-ls")
	if code != 0 || got != "No sessions." {
		t.Errorf("-ls: code=%d %q", code, got)
	}
	got, code = runScreeny(t, "", "-r")
	if code != 1 || !strings.Contains(got, "There is no screen to be resumed.") {
		t.Errorf("-r: code=%d %q", code, got)
	}
}

func TestDetachedBinaryLifecycle(t *testing.T) {
	needPty(t)
	dir, err := os.MkdirTemp("/tmp", "screeny-bin")
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(dir)
	sessDir := filepath.Join(dir, "sock")
	bin := filepath.Join(dir, "screeny")

	buildCmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	startCmd := exec.Command(bin, "-dm", "-S", "bg1", "sleep 5")
	startCmd.Env = append(os.Environ(), "SCREENY_SESSION_DIR="+sessDir)
	out, err := startCmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "[screeny session bg1 started, detached]") {
		t.Fatalf("start -dm: err=%v out=%q", err, out)
	}

	lsCmd := exec.Command(bin, "-ls")
	lsCmd.Env = append(os.Environ(), "SCREENY_SESSION_DIR="+sessDir)
	lsOut, err := lsCmd.CombinedOutput()
	if err != nil || !strings.Contains(string(lsOut), "bg1") || !strings.Contains(string(lsOut), "Detached") {
		t.Fatalf("-ls: err=%v out=%q", err, lsOut)
	}

	// Clean up daemon process
	t.Setenv("SCREENY_SESSION_DIR", sessDir)
	for _, s := range sessList() {
		if s.name == "bg1" && s.pid > 0 {
			if p, err := os.FindProcess(s.pid); err == nil {
				p.Kill()
			}
		}
	}
}

func TestScreenyUI(t *testing.T) {
	needPty(t)
	t.Setenv("SHELL", "/bin/sh")

	// F2 F2 F1 (help), then input ends
	runScreeny(t, "\x1bOQ\x00\x1bOQ\x00\x1bOP", "-n")
	if m := scr(0); !strings.HasPrefix(m, "  Screen   Window   Edit   Options   Help") {
		t.Errorf("menu bar %q", m)
	}
	if tb := scr(22); !strings.Contains(tb, "0 sh") || !strings.Contains(tb, "2*sh") {
		t.Errorf("tabs %q", tb)
	}
	if b := scr(23); !strings.HasPrefix(b, " F1Help") {
		t.Errorf("key bar %q", b)
	}

	// cascading window 0 leaves a transparent 2x1 drop shadow over the ░ desktop
	runScreeny(t, "\x01\x00:\x00cascade\r", "-n")
	desk := style("blue on_c7")
	wantShadow := shadeStyle(desk, 0.5)
	for _, pt := range [][2]int{{2, 60}, {2, 61}, {16, 2}, {16, 61}} {
		c := back[pt[0]*cols+pt[1]]
		if c.r != '░' || c.s != wantShadow {
			t.Errorf("shadow cell (%d,%d) = (%q, style=%d), want ('░', style=%d)", pt[0], pt[1], c.r, c.s, wantShadow)
		}
	}

	// ctrl-a then Q asks before quitting; y confirms
	runScreeny(t, "\x01\x00Q\x00y", "-n")
	found := false
	for r := 0; r < 24; r++ {
		if strings.Contains(scr(r), "Quit the session") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("confirm dialog missing:\n%q", scr(12))
	}

	// F12 in -n mode shows "Not a session" status message
	runScreeny(t, "\x1b[24~", "-n")
	if !strings.Contains(scr(23), "Not a session") {
		t.Errorf("detach in -n mode: %q", scr(23))
	}

	// Ctrl-A : title demo and Ctrl-A : hardcopy <file>
	hc := filepath.Join(t.TempDir(), "out.txt")
	runScreenyDelayed(t, 40*time.Millisecond, "\x01\x00:\x00title demo\r\x00\x01\x00:\x00hardcopy "+hc+"\r", "-n", "echo hello-screeny; sleep 1")
	if !strings.Contains(scr(22), "0*demo") {
		t.Errorf("title rename missing in tab strip: %q", scr(22))
	}
	if data, err := os.ReadFile(hc); err != nil || !strings.Contains(string(data), "hello-screeny") {
		t.Errorf("hardcopy %s err=%v data=%q", hc, err, string(data))
	}
}
