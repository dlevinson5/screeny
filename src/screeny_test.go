package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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
	if !strings.Contains(content, fmt.Sprintf("screeny %s", ver)) {
		t.Errorf("About is missing version %q:\n%s", ver, content)
	}
	var buildLine string
	for _, line := range strings.Split(content, "\n") {
		if i := strings.Index(line, "Build:"); i >= 0 {
			buildLine = strings.TrimSpace(line[i:])
			break
		}
	}
	buildParts := strings.Fields(strings.TrimPrefix(buildLine, "Build:"))
	buildText := ""
	if len(buildParts) > 0 {
		buildText = buildParts[0]
	}
	build, err := strconv.Atoi(buildText)
	if buildLine == "" || err != nil || build != buildNum || buildNum < 1000 {
		t.Errorf("About build number = %q, want %d (>= 1000)", buildLine, buildNum)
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
