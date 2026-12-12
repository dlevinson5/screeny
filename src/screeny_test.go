package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type chunkReader struct {
	c     []string
	delay time.Duration
}

type timedReader struct {
	chunks []string
	delays []time.Duration
}

func (r *timedReader) Read(p []byte) (int, error) {
	if len(r.chunks) == 0 {
		return 0, io.EOF
	}
	c := r.chunks[0]
	r.chunks = r.chunks[1:]
	d := r.delays[0]
	r.delays = r.delays[1:]
	if d > 0 {
		time.Sleep(d)
	}
	return copy(p, c), nil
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
	return runScreenyWithInput(t, &chunkReader{c: strings.Split(keysIn, "\x00"), delay: delay}, args...)
}

func runScreenyWithInput(t *testing.T, input io.Reader, args ...string) (string, int) {
	t.Helper()
	resetTerm()
	ptyReset()
	resetUI()
	var b bytes.Buffer
	oi, oo := in, out
	in, out = input, &b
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

func TestKittyKeyDecode(t *testing.T) {
	resetTerm()
	var got []string
	for _, part := range []string{
		"\x1b",
		"[57443;1:1u\x1b[57443;1:2u\x1b[57443;1:3u",
		"\x1b[57449;1:1u\x1b[97;1:1;97u\x1b[97;2:1;65u\x1b[98;5:2;2u\x1b[1;1:1A\x1b[120;3:1u",
	} {
		got = append(got, decode([]byte(part))...)
	}
	want := []string{"a", "A", "ctrl-b", "up", "alt-x"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("decoded keys %q, want %q", got, want)
	}
}

func TestCtrlKeyDecode(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		want  []string
	}{
		{"left Ctrl press", "\x1b[57442;1:1u", nil},
		{"left Ctrl repeat", "\x1b[57442;1:2u", nil},
		{"left Ctrl release", "\x1b[57442;1:3u", nil},
		{"right Ctrl press", "\x1b[57448;1:1u", nil},
		{"right Ctrl release", "\x1b[57448;1:3u", nil},
		{"Shift+Esc Kitty", "\x1b[27;2:1u", []string{"shift-esc"}},
		{"plain Escape Kitty", "\x1b[27;1u", []string{"esc"}},
		{"Shift+Esc xterm", "\x1b[27;2;27~", []string{"shift-esc"}},
		{"plain Escape xterm", "\x1b[27;1;27~", []string{"esc"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetTerm()
			got := decode([]byte(tc.input))
			if fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Errorf("decode(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}

	resetTerm()
	if got := decode([]byte("\x1b[57442;")); len(got) != 0 {
		t.Fatalf("partial Ctrl sequence decoded as %q", got)
	}
	if got := decode([]byte("1:1u")); len(got) != 0 {
		t.Errorf("fragmented Ctrl sequence decoded as %q, want no key", got)
	}

	for i, input := range []string{"\x1b[57443;3:1u", "\x1b[57449;3:1u"} {
		t.Run(fmt.Sprintf("legacy modifier %d", i), func(t *testing.T) {
			resetTerm()
			if got := decode([]byte(input)); len(got) != 0 {
				t.Errorf("decode(%q) = %q, want no key", input, got)
			}
		})
	}
	resetTerm()
	if got := decode([]byte("\x1b[120;3:1u")); fmt.Sprint(got) != fmt.Sprint([]string{"alt-x"}) {
		t.Errorf("Kitty Alt+x decoded as %q, want [alt-x]", got)
	}
}

func TestKittyAssociatedText(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"\x1b[0;;229u", []string{"å"}},
		{"\x1b[0;;104:105u", []string{"h", "i"}},
		{"\x1b[97;;97u", []string{"a"}},
	} {
		resetTerm()
		got := decode([]byte(tc.input))
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("decode(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestKittyKeyboardModeLifecycle(t *testing.T) {
	resetTerm()
	var b bytes.Buffer
	oi, oo := in, out
	in, out = &chunkReader{}, &b
	defer func() {
		in, out = oi, oo
		resetTerm()
	}()
	tty(true)
	tty(false)
	if !strings.Contains(b.String(), "\x1b[>26u") {
		t.Errorf("terminal entry did not push Kitty keyboard mode: %q", b.String())
	}
	if !strings.Contains(b.String(), "\x1b[<u") {
		t.Errorf("terminal exit did not restore Kitty keyboard mode: %q", b.String())
	}
}

func TestAttachEntersKittyKeyboardMode(t *testing.T) {
	resetTerm()
	var b bytes.Buffer
	oi, oo := in, out
	in, out = &chunkReader{}, &b
	defer func() {
		in, out = oi, oo
		resetTerm()
	}()
	if got, ok := inputKey("attach"); !ok || got != "resize" {
		t.Fatalf("attach event returned %q, want resize", got)
	}
	if !strings.Contains(b.String(), "\x1b[>26u") {
		t.Errorf("session attach did not push Kitty keyboard mode: %q", b.String())
	}
}

func TestJoinKeyboardModeLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name   string
		chunks []string
		pops   int
	}{
		{"normal detach", []string{enterSeq, leaveSeq}, 1},
		{"fragmented detach", []string{enterSeq[:len(enterSeq)-2], enterSeq[len(enterSeq)-2:], leaveSeq[:3], leaveSeq[3:]}, 1},
		{"connection lost", []string{enterSeq}, 1},
		{"closed before attach", nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			d := &joinDisplay{out: &b}
			for _, chunk := range tc.chunks {
				if _, err := d.Write([]byte(chunk)); err != nil {
					t.Fatal(err)
				}
			}
			d.leave()
			if got := strings.Count(b.String(), "\x1b[<u"); got != tc.pops {
				t.Errorf("keyboard mode popped %d times, want %d: %q", got, tc.pops, b.String())
			}
		})
	}
}

func TestDaemonTTYDoesNotEnterOrLeaveClient(t *testing.T) {
	resetTerm()
	var b bytes.Buffer
	oi, oo, oldSS := in, out, ss
	in, out, ss = &chunkReader{}, &b, &sess{rows: 24, cols: 80}
	defer func() {
		in, out, ss = oi, oo, oldSS
		resetTerm()
	}()
	tty(true)
	tty(false)
	if b.Len() != 0 {
		t.Errorf("daemon tty wrote terminal sequences outside attach/detach: %q", b.String())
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

func TestCtrlHoldDoesNotOpenMenuAndF10StillWorks(t *testing.T) {
	needPty(t)
	t.Setenv("SHELL", "/bin/sh")
	input := &timedReader{
		chunks: []string{"\x1b[57442;1:1u", "\x1b[57442;1:3u"},
		delays: []time.Duration{0, 3100 * time.Millisecond},
	}
	output, _ := runScreenyWithInput(t, input, "-n")
	if strings.Contains(output, "New window") {
		t.Errorf("holding Ctrl opened the Screen menu:\n%s", output)
	}
	output, _ = runScreeny(t, "\x1b[21~", "-n")
	if !strings.Contains(output, "New window") {
		t.Errorf("F10 did not open the Screen menu:\n%s", output)
	}
}

func TestShiftEscapeDoesNotTriggerF10(t *testing.T) {
	needPty(t)
	t.Setenv("SHELL", "/bin/sh")
	for _, key := range []string{"\x1b[27;2:1u", "\x1b[27;2;27~"} {
		output, _ := runScreeny(t, key, "-n")
		if strings.Contains(output, "New window") {
			t.Errorf("Shift+Esc %q opened the Screen menu:\n%s", key, output)
		}
	}
}

func TestStandaloneOptionAltDoesNotTriggerF10(t *testing.T) {
	needPty(t)
	t.Setenv("SHELL", "/bin/sh")
	modifiers := strings.Join([]string{
		"\x1b[57443;3:1u", "\x1b[57443;3:2u", "\x1b[57443;3:3u",
		"\x1b[57449;3:1u", "\x1b[57449;3:2u", "\x1b[57449;3:3u",
	}, "\x00")
	output, _ := runScreeny(t, modifiers, "-n")
	if strings.Contains(output, "New window") {
		t.Errorf("standalone Option/Alt opened the Screen menu:\n%s", output)
	}

	runScreeny(t, "\x1b[21~\x00"+modifiers+"\x00\r", "-n")
	if !strings.Contains(scr(22), "1*sh") {
		t.Errorf("standalone Option/Alt closed the F10 menu before Enter: %q", scr(22))
	}
}

func TestAboutIncludesVersionAndBuild(t *testing.T) {
	needPty(t)
	t.Setenv("SHELL", "/bin/sh")
	resetTerm()
	ptyReset()
	resetUI()
	var b bytes.Buffer
	oi, oo := in, out
	in, out = strings.NewReader("x"), &b
	defer func() {
		in, out = oi, oo
		ptyReset()
		resetUI()
		resetTerm()
	}()
	newwin("sleep 1")

	act("about")
	var screen strings.Builder
	for r := 0; r < rows; r++ {
		screen.WriteString(scr(r))
		screen.WriteByte('\n')
	}
	content := screen.String()
	want := fmt.Sprintf("screeny %s (build %d)", ver, buildNum)
	if buildNum < 1000 || !strings.Contains(content, want) {
		t.Errorf("About is missing %q (buildNum=%d):\n%s", want, buildNum, content)
	}
	if strings.Contains(content, "Build:") {
		t.Errorf("About should show build inline, not on a separate Build: line:\n%s", content)
	}
}

func TestMenuStyles(t *testing.T) {
	needPty(t)
	t.Setenv("SHELL", "/bin/sh")

	// Closed menu bar has uniform black on_c7 across all menu titles
	runScreeny(t, "\x1bOQ\x00\x1bOQ\x00\x1bOP", "-n")
	closedSt := style("black on_c7")
	for i, nm := range mn {
		for off := 0; off < runeLen(nm)+2; off++ {
			c := back[MX[i]+off]
			if c.s != closedSt {
				t.Errorf("closed menu %q col %d style=%d, want %d", nm, MX[i]+off, c.s, closedSt)
			}
		}
	}

	// Open menu bar and dropdown items have uniform styles without red first letters
	resetTerm()
	ptyReset()
	resetUI()
	var b bytes.Buffer
	oi, oo := in, out
	in, out = &chunkReader{}, &b
	defer func() {
		in, out = oi, oo
		ptyReset()
	}()
	newwin("sleep 1")

	openSt := style("black on_green")
	for miIdx, its := range mi {
		in = &chunkReader{}
		if got := domenu(miIdx); got != "" {
			t.Errorf("menu %q returned action %q at EOF", mn[miIdx], got)
		}

		for i, nm := range mn {
			want := closedSt
			if i == miIdx {
				want = openSt
			}
			for off := 0; off < runeLen(nm)+2; off++ {
				c := back[MX[i]+off]
				if c.s != want {
					t.Errorf("open menu %q title col %d style=%d, want %d", mn[miIdx], MX[i]+off, c.s, want)
				}
			}
		}

		mw := 0
		for _, it := range its {
			mw = max(mw, runeLen(mlabel(it))+runeLen(it.key))
		}
		mw += 8
		mc := max(0, min(MX[miIdx], cols-mw-2))
		for i, it := range its {
			if it.label == "-" {
				continue
			}
			st := closedSt
			if i == 0 {
				st = openSt
			}
			label := mlabel(it)
			for off, r := range []rune(" " + label) {
				c := back[(2+i)*cols+mc+2+off]
				if c.r != r || c.s != st {
					t.Errorf("menu %q item %q label col %d = (%q, style=%d), want (%q, style=%d)", mn[miIdx], it.label, off, c.r, c.s, r, st)
				}
			}
			if it.key != "" {
				for off, r := range []rune(it.key) {
					c := back[(2+i)*cols+mc+mw-runeLen(it.key)-3+off]
					if c.r != r || c.s != st {
						t.Errorf("menu %q item %q shortcut col %d = (%q, style=%d), want (%q, style=%d)", mn[miIdx], it.label, off, c.r, c.s, r, st)
					}
				}
			}
		}
		if miIdx == 3 && !strings.HasPrefix(mlabel(its[0]), "[x] Monitor") {
			t.Errorf("Options monitor checkbox label = %q, want checked label", mlabel(its[0]))
		}
	}

	// Mnemonics continue to select the first matching item regardless of case.
	type mnemonicCheck struct {
		menu   int
		key    string
		action string
	}
	var checks []mnemonicCheck
	var keyInput strings.Builder
	for miIdx, its := range mi {
		seen := make(map[string]bool)
		for _, it := range its {
			if it.label == "-" {
				continue
			}
			letter := strings.ToLower(runeAt(it.label, 0))
			if seen[letter] {
				continue
			}
			seen[letter] = true
			for _, key := range []string{letter, strings.ToUpper(letter)} {
				checks = append(checks, mnemonicCheck{miIdx, key, it.action})
				keyInput.WriteString(key)
			}
		}
	}
	resetTerm()
	in = strings.NewReader(keyInput.String())
	for _, check := range checks {
		if got := domenu(check.menu); got != check.action {
			t.Errorf("menu %q mnemonic %q returned %q, want %q", mn[check.menu], check.key, got, check.action)
		}
	}
}

func TestMenuAndDialogHideCursor(t *testing.T) {
	setupFakeWin := func(input string) (*bytes.Buffer, func()) {
		resetTerm()
		resetUI()
		var b bytes.Buffer
		oi, oo := in, out
		in, out = strings.NewReader(input), &b
		v := newVT(19, 78, nil)
		v.cy, v.cx = 1, 24
		ptys[1] = &ptyS{v: v}
		W = []*window{{id: 1, n: 0, r: 1, c: 0, h: 21, w: 80, nm: "sh", zm: true}}
		return &b, func() {
			afterFlush = nil
			delete(ptys, 1)
			in, out = oi, oo
		}
	}

	assertHidden := func(name string, fn func()) {
		t.Helper()
		b, cleanup := setupFakeWin("")
		defer cleanup()
		flushes := 0
		lastCurR := 999
		afterFlush = func() {
			flushes++
			lastCurR = curR
		}
		fn()
		if flushes == 0 {
			t.Fatalf("%s: expected at least one flush", name)
		}
		if lastCurR != -1 {
			t.Fatalf("%s: cursor leaked at curR=%d (want -1)", name, lastCurR)
		}
		if strings.Contains(b.String(), "\x1b[?25h") {
			t.Fatalf("%s: emitted show-cursor sequence \\x1b[?25h: %q", name, b.String())
		}
	}

	assertHidden("edit-menu", func() { domenu(2) })
	assertHidden("yn", func() { yn("Close?") })
	assertHidden("pick", func() { pick("Windows", []string{"0 sh"}, 0) })
	assertHidden("note", func() { note("Help", []string{"line 1"}) })
	assertHidden("sessions", func() { sessionsDialog([]sessEntry{{name: "s1"}}) })

	// Verify draw() itself also suppresses setCurs while MO >= 0
	_, cleanup := setupFakeWin("")
	defer cleanup()
	MO = 2
	draw()
	if curR != -1 {
		t.Fatalf("draw() with MO=%d set curR=%d, want -1", MO, curR)
	}
}

func TestSessionQuitIPC(t *testing.T) {
	resetTerm()
	resetUI()
	dir, err := os.MkdirTemp("/tmp", "screeny-quit")
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("SCREENY_SESSION_DIR", dir)
	t.Setenv("SCREENY_DAEMON", "q1")
	oi, oo := in, out
	r, err := sessNew("q1", false)
	if err != nil || r != "daemon" {
		t.Fatalf("sessNew %q %v", r, err)
	}
	defer func() {
		sessCleanup()
		in, out = oi, oo
		resetTerm()
		resetUI()
	}()

	if err := sessQuit("q1"); err != nil {
		t.Fatalf("sessQuit(q1): %v", err)
	}
	if k := <-keys; k != "quit" {
		t.Fatalf("expected quit key, got %q", k)
	}
	if got := handleKey("quit"); got != "eof" || !eof.Load() {
		t.Fatalf("handleKey(quit) = %q, eof=%v; want eof, true", got, eof.Load())
	}
	if err := sessQuit("missing"); err == nil {
		t.Fatalf("expected error quitting nonexistent session")
	}

	// Stale socket file with no listener (ECONNREFUSED)
	staleLn, err := net.Listen("unix", sessPath("stale"))
	if err != nil {
		t.Fatalf("listen stale: %v", err)
	}
	staleLn.Close()
	if err := sessQuit("stale"); err == nil {
		t.Fatalf("expected error quitting stale socket")
	}

	// Server closing immediately without replying "ok\n"
	badLn, err := net.Listen("unix", sessPath("bad"))
	if err != nil {
		t.Fatalf("listen bad: %v", err)
	}
	defer badLn.Close()
	go func() {
		if c, err := badLn.Accept(); err == nil {
			c.Close()
		}
	}()
	if err := sessQuit("bad"); err == nil {
		t.Fatalf("expected error when server closes without ok")
	}
}

func TestOtherSessionsAndDialog(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "screeny-dlg")
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("SCREENY_SESSION_DIR", dir)

	startMockSess := func(name string, attached bool) (net.Listener, *atomic.Bool) {
		ln, err := net.Listen("unix", sessPath(name))
		if err != nil {
			t.Fatalf("listen %s: %v", name, err)
		}
		var quit atomic.Bool
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				line, _ := bufio.NewReader(c).ReadString('\n')
				switch strings.TrimSpace(line) {
				case "status":
					st := "detached"
					if attached {
						st = "attached"
					}
					fmt.Fprintf(c, "%s 99999\n", st)
				case "quit":
					quit.Store(true)
					io.WriteString(c, "ok\n")
					c.Close()
					ln.Close()
					os.Remove(sessPath(name))
					return
				}
				c.Close()
			}
		}()
		return ln, &quit
	}

	setupFakeUI := func(input io.Reader) func() {
		resetTerm()
		resetUI()
		dragOn = true
		var b bytes.Buffer
		oi, oo := in, out
		in, out = input, &b
		v := newVT(19, 78, nil)
		ptys[1] = &ptyS{v: v}
		W = []*window{{id: 1, n: 0, r: 1, c: 0, h: 21, w: 80, nm: "sh", zm: true}}
		return func() {
			afterFlush = nil
			delete(ptys, 1)
			in, out = oi, oo
		}
	}

	// 1. otherSessions filters current session when ss != nil, keeps "screeny" in -n mode (ss == nil)
	lnA, _ := startMockSess("alpha", true)
	defer lnA.Close()
	lnS, _ := startMockSess("screeny", false)
	defer lnS.Close()

	ss = nil
	gotAll := otherSessions()
	if len(gotAll) != 2 || gotAll[0].name != "alpha" || gotAll[1].name != "screeny" {
		t.Fatalf("-n mode otherSessions = %+v, want [alpha screeny]", gotAll)
	}
	ss = &sess{name: "alpha"}
	gotOther := otherSessions()
	if len(gotOther) != 1 || gotOther[0].name != "screeny" {
		t.Fatalf("daemon otherSessions = %+v, want [screeny]", gotOther)
	}
	ss = nil

	// 2. Scrollable dialog (> 5 items), [x] toggling, and Esc cancel
	entries := []sessEntry{
		{name: "s1"}, {name: "s2"}, {name: "s3"}, {name: "s4"},
		{name: "s5"}, {name: "s6", attached: true}, {name: "s7"},
	}
	// Down x5 -> Space (check s6) -> Down -> Space (check s7) -> Enter
	cleanup := setupFakeUI(strings.NewReader("\x1b[B\x1b[B\x1b[B\x1b[B\x1b[B \x1b[B \r"))
	var snapshots []string
	afterFlush = func() {
		var sb strings.Builder
		for r := 0; r < rows; r++ {
			sb.WriteString(scr(r))
			sb.WriteByte('\n')
		}
		snapshots = append(snapshots, sb.String())
	}
	picked := sessionsDialog(entries)
	cleanup()
	if len(picked) != 2 || picked[0] != "s6" || picked[1] != "s7" {
		t.Fatalf("sessionsDialog picked = %v, want [s6 s7]", picked)
	}
	if len(snapshots) < 8 {
		t.Fatalf("expected >=8 snapshots, got %d", len(snapshots))
	}
	// Initial frame: compact (10 rows tall max, shows s1..s5, has ▼, no ▲, no hint text)
	if !strings.Contains(snapshots[0], "[ ] s1") || !strings.Contains(snapshots[0], "[ ] s5") || strings.Contains(snapshots[0], "[ ] s6") {
		t.Fatalf("initial dialog frame wrong:\n%s", snapshots[0])
	}
	if strings.Contains(snapshots[0], "Space toggle") || strings.Contains(snapshots[0], "Tab focus") {
		t.Fatalf("sessions dialog should not display hint text:\n%s", snapshots[0])
	}
	if !strings.Contains(snapshots[0], "▼") || strings.Contains(snapshots[0], "▲") {
		t.Fatalf("initial scroll indicators wrong:\n%s", snapshots[0])
	}
	// After 5 Downs + Space: scrolled to s2..s6, s6 checked, both ▲ and ▼ shown
	mid := snapshots[6]
	if !strings.Contains(mid, "[x] s6") || !strings.Contains(mid, "▲") || !strings.Contains(mid, "▼") {
		t.Fatalf("scrolled mid frame wrong:\n%s", mid)
	}

	// PgDn, End, wheeldown, Up, PgUp, Home, wheelup navigation
	// Start at 0 -> PgDn (5) -> Space (check s6) -> End (6) -> wheelup (5) -> Up (4) -> PgUp (0) -> wheeldown (1) -> Space (check s2) -> Home (0) -> Enter
	navChunks := "\x1b[6~\x00 \x00\x1b[F\x00\x1b[<64;20;10M\x00\x1b[A\x00\x1b[5~\x00\x1b[<65;20;10M\x00 \x00\x1b[H\x00\r"
	cleanup = setupFakeUI(&chunkReader{c: strings.Split(navChunks, "\x00")})
	pickedNav := sessionsDialog(entries)
	cleanup()
	if len(pickedNav) != 2 || pickedNav[0] != "s2" || pickedNav[1] != "s6" {
		t.Fatalf("scroll nav picked = %v, want [s2 s6]", pickedNav)
	}

	// Resize taller while scrolled to bottom must not panic (top + vh > n)
	resizeChunks := "\x1b[F\x00\x1b[A\x00\r"
	cleanup = setupFakeUI(&chunkReader{c: strings.Split(resizeChunks, "\x00")})
	rows, cols = 12, 40
	flushes := 0
	afterFlush = func() {
		flushes++
		if flushes == 2 {
			// After End scrolled to bottom (vh=2, sel=6, top=5), grow terminal to 24x80 (vh=5)
			rows, cols = 24, 80
		}
	}
	pickedResize := sessionsDialog(entries)
	cleanup()
	if pickedResize == nil {
		t.Fatalf("resize while scrolled returned nil")
	}

	// Esc cancels and returns nil
	cleanup = setupFakeUI(strings.NewReader(" \x1b"))
	if got := sessionsDialog(entries); got != nil {
		cleanup()
		t.Fatalf("Esc returned %v, want nil", got)
	}
	cleanup()

	// Mouse button & cancel hitboxes on 24x80 (vh=5, h=10, r=7, w=40, c=20, okc=35, cnc=47)
	// 1) Toggle row 0 (r+1=8, c+2=22 -> 1-based 23;9) then press+release Close button (r+vh+2=14, okc+2=37 -> 38;15)
	cleanup = setupFakeUI(&chunkReader{c: []string{"\x1b[<0;23;9M", "\x1b[<0;38;15M", "\x1b[<0;38;15m"}})
	if got := sessionsDialog(entries); len(got) != 1 || got[0] != "s1" {
		cleanup()
		t.Fatalf("Close button click = %v, want [s1]", got)
	}
	cleanup()

	// Tab / Shift-Tab navigation between list -> Close -> Cancel -> list
	// Toggle s1 -> Tab (Close) -> Space/Enter wouldn't run Cancel; Tab (Cancel) -> Left (Close) -> Right (Cancel) -> Tab (list) -> Down (s2) -> Space (check s2) -> Tab (Close) -> Enter
	tabChunks := "\x00 \x00\t\x00\t\x00\x1b[D\x00\x1b[C\x00\t\x00\x1b[B\x00 \x00\t\x00\r"
	cleanup = setupFakeUI(&chunkReader{c: strings.Split(tabChunks, "\x00")})
	if got := sessionsDialog(entries); len(got) != 2 || got[0] != "s1" || got[1] != "s2" {
		cleanup()
		t.Fatalf("Tab round-trip picked = %v, want [s1 s2]", got)
	}
	cleanup()

	// Tab to Cancel then Enter (or Space) cancels and returns nil
	cleanup = setupFakeUI(&chunkReader{c: []string{" ", "\t", "\t", "\r"}})
	if got := sessionsDialog(entries); got != nil {
		cleanup()
		t.Fatalf("Tab to Cancel + Enter = %v, want nil", got)
	}
	cleanup()

	// Shift-Tab from list wraps to Cancel, Space cancels
	cleanup = setupFakeUI(&chunkReader{c: []string{" ", "\x1b[Z", " "}})
	if got := sessionsDialog(entries); got != nil {
		cleanup()
		t.Fatalf("Shift-Tab to Cancel + Space = %v, want nil", got)
	}
	cleanup()

	// 2) Cancel button (r+vh+2=14, cnc+2=49 -> 50;15) returns nil even after toggling
	cleanup = setupFakeUI(&chunkReader{c: []string{" ", "\x1b[<0;50;15M", "\x1b[<0;50;15m"}})
	if got := sessionsDialog(entries); got != nil {
		cleanup()
		t.Fatalf("Cancel button click = %v, want nil", got)
	}
	cleanup()

	// 3) [■] close gadget (r=7, c+3=23 -> 24;8) returns nil
	cleanup = setupFakeUI(&chunkReader{c: []string{" ", "\x1b[<0;24;8M"}})
	if got := sessionsDialog(entries); got != nil {
		cleanup()
		t.Fatalf("[■] gadget click = %v, want nil", got)
	}
	cleanup()

	// 4) Outside dialog click (0, 0 -> 1;1) returns nil
	cleanup = setupFakeUI(&chunkReader{c: []string{" ", "\x1b[<0;1;1M"}})
	if got := sessionsDialog(entries); got != nil {
		cleanup()
		t.Fatalf("outside click = %v, want nil", got)
	}
	cleanup()

	// Mouse click toggles a row on small terminal (12x40) without panicking
	cleanup = setupFakeUI(&chunkReader{c: []string{"\x1b[<0;20;4M", "\r"}})
	rows, cols = 12, 40
	pickedSmall := sessionsDialog(entries)
	cleanup()
	if len(pickedSmall) != 1 || pickedSmall[0] != "s1" {
		t.Fatalf("small terminal click+enter = %v, want [s1]", pickedSmall)
	}

	// 3. act("sessions") integration with mock sockets (alpha, beta, screeny -> beta is index 1)
	lnB, quitB := startMockSess("beta", false)
	defer lnB.Close()
	cleanup = setupFakeUI(&chunkReader{c: []string{"\x1b[B", " ", "\r"}})
	act("sessions")
	cleanup()
	if !quitB.Load() || MSG != "Closed 1 session" {
		t.Fatalf("expected beta to be quit; quitB=%v MSG=%q", quitB.Load(), MSG)
	}

	// Zero checked items via Close button press+release (2 items -> vh=2, h=7, r=8, w=40, c=20, okc=35, btn row r+vh+2=12 -> 1-based 38;13)
	cleanup = setupFakeUI(&chunkReader{c: []string{"\x1b[<0;38;13M", "\x1b[<0;38;13m"}})
	act("sessions")
	cleanup()
	if MSG != "No sessions selected" {
		t.Fatalf("0-selected MSG = %q, want %q", MSG, "No sessions selected")
	}

	// Zero other sessions -> "No other sessions"
	lnA.Close()
	os.Remove(sessPath("alpha"))
	lnS.Close()
	os.Remove(sessPath("screeny"))
	cleanup = setupFakeUI(strings.NewReader(""))
	act("sessions")
	cleanup()
	if MSG != "No other sessions" {
		t.Fatalf("empty MSG = %q, want %q", MSG, "No other sessions")
	}
}

func TestNoteScrollHint(t *testing.T) {
	runNote := func(action string) string {
		resetTerm()
		resetUI()
		var b bytes.Buffer
		oi, oo := in, out
		in, out = strings.NewReader("x"), &b
		ptys[1] = &ptyS{v: newVT(19, 78, nil)}
		W = []*window{{id: 1, n: 0, r: 1, c: 0, h: 21, w: 80, nm: "sh", zm: true}}
		defer func() {
			delete(ptys, 1)
			in, out = oi, oo
		}()
		act(action)
		var sb strings.Builder
		for r := 0; r < rows; r++ {
			sb.WriteString(scr(r))
			sb.WriteByte('\n')
		}
		return sb.String()
	}

	about := runNote("about")
	if strings.Contains(about, "Up/Down scroll") {
		t.Fatalf("About dialog should not mention scrolling when there is nothing to scroll:\n%s", about)
	}
	if strings.Contains(about, "Esc or any key closes") {
		t.Fatalf("About dialog should not show the close hint:\n%s", about)
	}

	help := runNote("help")
	if !strings.Contains(help, "Up/Down scroll, Esc or any key closes") {
		t.Fatalf("Help dialog should show scroll hint when scrollable:\n%s", help)
	}
}

func TestDialogButtonStyles(t *testing.T) {
	defSt := style("bold white on_green")
	unselectedSt := style("black on_green")

	checkUniform := func(name string, row, col int, lbl string, want uint32) {
		t.Helper()
		txt := "  " + lbl + "  "
		for off, r := range []rune(txt) {
			c := back[row*cols+col+off]
			if c.r != r || c.s != want {
				t.Errorf("%s button %q col %d = (%q, style=%d), want (%q, style=%d)", name, lbl, off, c.r, c.s, r, want)
			}
		}
	}

	checkPressed := func(name string, row, col int, lbl string, want uint32) {
		t.Helper()
		bgSt := style("black on_c7")
		if c := back[row*cols+col]; c.r != ' ' || c.s != bgSt {
			t.Errorf("%s pressed %q left col = (%q, style=%d), want (' ', style=%d)", name, lbl, c.r, c.s, bgSt)
		}
		checkUniform(name+"-pressed", row, col+1, lbl, want)
		bw := runeLen("  " + lbl + "  ")
		for off := 1; off <= bw; off++ {
			if c := back[(row+1)*cols+col+off]; c.r != ' ' || c.s != bgSt {
				t.Errorf("%s pressed %q bottom shadow +%d = (%q, style=%d), want (' ', style=%d)", name, lbl, off, c.r, c.s, bgSt)
			}
		}
	}

	runDlg := func(input io.Reader, fn func()) {
		resetTerm()
		resetUI()
		dragOn = true
		var b bytes.Buffer
		oi, oo := in, out
		in, out = input, &b
		ptys[1] = &ptyS{v: newVT(19, 78, nil)}
		W = []*window{{id: 1, n: 0, r: 1, c: 0, h: 21, w: 80, nm: "sh", zm: true}}
		defer func() {
			afterFlush = nil
			delete(ptys, 1)
			in, out = oi, oo
		}()
		fn()
	}

	// ask: initial focus on input box -> both buttons unselected; Tab -> OK; Tab -> Cancel; Shift-Tab -> OK; Tab+Tab -> input
	runDlg(strings.NewReader(""), func() {
		ask("Rename", "Title:", "x")
		w := min(cols-4, max(44, runeLen("Title:")+6))
		r := rows/2 - 4
		c := (cols - w) / 2
		checkUniform("ask", r+5, c+w-22, "OK", unselectedSt)
		checkUniform("ask", r+5, c+w-13, "Cancel", unselectedSt)
		if curR != r+3 {
			t.Errorf("ask input focus curR=%d, want %d", curR, r+3)
		}
	})

	for _, tc := range []struct {
		name               string
		input              string
		wantOK, wantCancel uint32
		wantCurs           int
	}{
		{"ask-tab-ok", "\t", defSt, unselectedSt, -1},
		{"ask-tab-cancel", "\t\t", unselectedSt, defSt, -1},
		{"ask-shifttab-ok", "\t\x00\t\x00\x1b[Z", defSt, unselectedSt, -1},
		{"ask-tab-wrap-input", "\t\x00\t\x00\t", unselectedSt, unselectedSt, 8 + 3},
	} {
		runDlg(&chunkReader{c: strings.Split(tc.input, "\x00")}, func() {
			ask("Rename", "Title:", "x")
			w := min(cols-4, max(44, runeLen("Title:")+6))
			r := rows/2 - 4
			c := (cols - w) / 2
			checkUniform(tc.name, r+5, c+w-22, "OK", tc.wantOK)
			checkUniform(tc.name, r+5, c+w-13, "Cancel", tc.wantCancel)
			if tc.wantCurs == -1 && curR != -1 {
				t.Errorf("%s curR=%d, want -1", tc.name, curR)
			} else if tc.wantCurs != -1 && curR != r+3 {
				t.Errorf("%s curR=%d, want %d", tc.name, curR, r+3)
			}
		})
	}

	// ask: Tab to Cancel + Enter cancels; Tab to OK + Space accepts
	runDlg(&chunkReader{c: []string{"\t", "\t", "\r"}}, func() {
		if s, ok := ask("Command", "Prompt:", "abc"); ok || s != "" {
			t.Errorf("ask Tab->Cancel+Enter = (%q, %v), want (\"\", false)", s, ok)
		}
	})
	runDlg(&chunkReader{c: []string{"\t", " "}}, func() {
		if s, ok := ask("Command", "Prompt:", "abc"); !ok || s != "abc" {
			t.Errorf("ask Tab->OK+Space = (%q, %v), want (\"abc\", true)", s, ok)
		}
	})

	// ask: mouse press shifts green OK button over shadow before release accepts
	wAsk := min(cols-4, max(44, runeLen("Prompt:")+6))
	rAsk := rows/2 - 4
	cAsk := (cols - wAsk) / 2
	okcAsk := cAsk + wAsk - 22
	askPress := fmt.Sprintf("\x1b[<0;%d;%dM", okcAsk+2, rAsk+6)
	askRel := fmt.Sprintf("\x1b[<0;%d;%dm", okcAsk+2, rAsk+6)
	runDlg(&chunkReader{c: []string{askPress, askRel}}, func() {
		flushes := 0
		checked := 0
		afterFlush = func() {
			flushes++
			if flushes == 2 || flushes == 3 {
				checkPressed("ask", rAsk+5, okcAsk, "OK", defSt)
				checked++
			}
		}
		if s, ok := ask("Command", "Prompt:", "hi"); !ok || s != "hi" {
			t.Errorf("ask mouse press+release = (%q, %v), want (\"hi\", true)", s, ok)
		}
		if checked != 2 {
			t.Errorf("ask pressed frames observed = %d, want 2 (press and held after release)", checked)
		}
	})

	// yn: Yes selected initially, Tab moves to No, mouse press shifts Yes over shadow before release
	runDlg(strings.NewReader(""), func() {
		yn("Close?")
		w := min(cols-4, max(38, runeLen("Close?")+6))
		r := rows/2 - 3
		c := (cols - w) / 2
		bx := c + w/2 - 9
		checkUniform("yn", r+4, bx, "Yes", defSt)
		checkUniform("yn", r+4, bx+10, "No", unselectedSt)
	})
	runDlg(&chunkReader{c: []string{"\t", "\r"}}, func() {
		if yn("Close?") {
			t.Errorf("yn Tab->No+Enter returned true, want false")
		}
	})
	wYn := min(cols-4, max(38, runeLen("Close?")+6))
	rYn := rows/2 - 3
	cYn := (cols - wYn) / 2
	bxYn := cYn + wYn/2 - 9
	ynPress := fmt.Sprintf("\x1b[<0;%d;%dM", bxYn+2, rYn+5)
	ynRel := fmt.Sprintf("\x1b[<0;%d;%dm", bxYn+2, rYn+5)
	runDlg(&chunkReader{c: []string{ynPress, ynRel}}, func() {
		flushes := 0
		checked := 0
		afterFlush = func() {
			flushes++
			if flushes == 2 || flushes == 3 {
				checkPressed("yn", rYn+4, bxYn, "Yes", defSt)
				checked++
			}
		}
		if !yn("Close?") {
			t.Errorf("yn mouse press+release returned false, want true")
		}
		if checked != 2 {
			t.Errorf("yn pressed frames observed = %d, want 2 (press and held after release)", checked)
		}
	})

	// sessionsDialog: initial unselected, button spacing, Tab cycling, and mouse press over shadow
	runDlg(strings.NewReader(""), func() {
		sessionsDialog([]sessEntry{{name: "s1"}})
		vh := 1
		h := vh + 5
		w := 40
		r := (rows - h) / 2
		c := (cols - w) / 2
		okc := c + w - 25
		cnc := c + w - 13
		btnRow := r + vh + 2
		checkUniform("sessions", btnRow, okc, "Close", unselectedSt)
		checkUniform("sessions", btnRow, cnc, "Cancel", unselectedSt)

		// Standard button spacing: '▄' shadow immediately after Close, then 2 blank spaces before Cancel
		bgSt := style("black on_c7")
		if got := back[btnRow*cols+okc+9]; got.r != '▄' || got.s != bgSt {
			t.Errorf("Close right shadow = (%q, style=%d), want ('▄', style=%d)", got.r, got.s, bgSt)
		}
		for gap := 1; gap <= 2; gap++ {
			if got := back[btnRow*cols+okc+9+gap]; got.r != ' ' || got.s != bgSt {
				t.Errorf("button gap col +%d = (%q, style=%d), want (' ', style=%d)", gap, got.r, got.s, bgSt)
			}
		}
	})

	// Tab highlights Close, second Tab highlights Cancel
	for _, tc := range []struct {
		name               string
		input              string
		wantClose, wantCan uint32
	}{
		{"tab-close", "\t", defSt, unselectedSt},
		{"tab-cancel", "\t\t", unselectedSt, defSt},
	} {
		runDlg(&chunkReader{c: strings.Split(tc.input, "")}, func() {
			sessionsDialog([]sessEntry{{name: "s1"}})
			vh := 1
			h := vh + 5
			w := 40
			r := (rows - h) / 2
			c := (cols - w) / 2
			checkUniform(tc.name, r+vh+2, c+w-25, "Close", tc.wantClose)
			checkUniform(tc.name, r+vh+2, c+w-13, "Cancel", tc.wantCan)
		})
	}

	// sessionsDialog mouse press shifts Close button over its shadow before release (vh=1, h=6, r=9, btnRow=12 -> 1-based 38;13)
	runDlg(&chunkReader{c: []string{"\x1b[<0;38;13M", "\x1b[<0;38;13m"}}, func() {
		flushes := 0
		checked := false
		afterFlush = func() {
			flushes++
			if flushes == 2 {
				checkPressed("sessions", 12, 35, "Close", defSt)
				checked = true
			}
		}
		res := sessionsDialog([]sessEntry{{name: "s1"}})
		if res == nil || len(res) != 0 {
			t.Errorf("sessions mouse press+release = %v, want []", res)
		}
		if !checked {
			t.Errorf("sessions pressed frame was not observed")
		}
	})
}
