package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"
)

type cell struct {
	r rune
	s uint32
}

type cellStyleMeta struct {
	attr   uint8 // 1 bold, 2 dim, 4 italic, 8 ul, 16 rev
	fg, bg int16 // -1 default, 0..255
}

var (
	out         io.Writer = os.Stdout
	in          io.Reader = os.Stdin
	cols, rows            = 80, 24
	front, back []cell
	rawOn       bool
	savedTTY    string
	keys        = make(chan string, 256)
	inflight    atomic.Bool
	eof         atomic.Bool
	mouseR      int
	mouseC      int
	curR, curC  = -1, 0
	styles      = []string{"\x1b[0m"}
	styleMeta   = []cellStyleMeta{{fg: -1, bg: -1}}
	styleID     = map[string]uint32{"": 0}
	shadeCache  = map[uint64]uint32{}
	afterFlush  func()
	sigOnce     sync.Once
	decodeMu    sync.Mutex
	decodeBuf   []byte
	decodeAt    time.Time
)

func resetTerm() {
	back, front, rawOn, savedTTY, cols, rows = nil, nil, false, "", 80, 24
	keys = make(chan string, 256)
	inflight.Store(false)
	eof.Store(false)
	curR, dragOn = -1, false
	decodeMu.Lock()
	decodeBuf = nil
	decodeAt = time.Time{}
	decodeMu.Unlock()
}

var (
	sgrCode = map[string]string{"bold": "1", "dim": "2", "italic": "3", "ul": "4", "rev": "7"}
	sgrAttr = map[string]uint8{"bold": 1, "dim": 2, "italic": 4, "ul": 8, "rev": 16}
	colors  = map[string]int{"black": 30, "red": 31, "green": 32, "yellow": 33, "blue": 34, "magenta": 35, "cyan": 36, "white": 37, "gray": 90}
)

// style turns "bold red on_blue" (or c0..c255 / on_c0..) into an interned style id.
func style(s string) uint32 {
	if id, ok := styleID[s]; ok {
		return id
	}
	codes := []string{"0"}
	meta := cellStyleMeta{fg: -1, bg: -1}
	for _, w := range strings.Fields(s) {
		c, ok := sgrCode[w]
		if ok {
			meta.attr |= sgrAttr[w]
		} else {
			bg, name := strings.HasPrefix(w, "on_"), strings.TrimPrefix(w, "on_")
			n, err := strconv.Atoi(strings.TrimPrefix(name, "c"))
			base := map[bool]string{false: "38;5;", true: "48;5;"}[bg]
			if cc, found := colors[name]; found {
				idx := int16(cc - 30)
				if name == "gray" {
					idx = 8
				}
				if bg {
					cc += 10
					meta.bg = idx
				} else {
					meta.fg = idx
				}
				c = strconv.Itoa(cc)
			} else if err == nil && strings.HasPrefix(name, "c") && n >= 0 && n <= 255 {
				c = base + strconv.Itoa(n)
				if bg {
					meta.bg = int16(n)
				} else {
					meta.fg = int16(n)
				}
			} else {
				panic(fmt.Sprintf("bad style %q", w))
			}
		}
		codes = append(codes, c)
	}
	styles = append(styles, "\x1b["+strings.Join(codes, ";")+"m")
	styleMeta = append(styleMeta, meta)
	styleID[s] = uint32(len(styles) - 1)
	return styleID[s]
}

var xterm16 = [16][3]int{
	{0, 0, 0}, {170, 0, 0}, {0, 170, 0}, {170, 170, 0},
	{0, 0, 170}, {170, 0, 170}, {0, 170, 170}, {192, 192, 192},
	{128, 128, 128}, {255, 85, 85}, {85, 255, 85}, {255, 255, 85},
	{85, 85, 255}, {255, 85, 255}, {85, 255, 255}, {255, 255, 255},
}
var cube6 = [6]int{0, 95, 135, 175, 215, 255}

func colorRGB(c int16) (int, int, int) {
	if c < 16 {
		rgb := xterm16[c]
		return rgb[0], rgb[1], rgb[2]
	}
	if c < 232 {
		i := int(c - 16)
		return cube6[i/36], cube6[(i/6)%6], cube6[i%6]
	}
	v := 8 + int(c-232)*10
	return v, v, v
}

func nearest256(r, g, b int) int16 {
	near := func(v int) int {
		bi, bd := 0, 1<<30
		for i, cv := range cube6 {
			if d := (v - cv) * (v - cv); d < bd {
				bi, bd = i, d
			}
		}
		return bi
	}
	ri, gi, bi := near(r), near(g), near(b)
	dr, dg, db := r-cube6[ri], g-cube6[gi], b-cube6[bi]
	best, bestD := int16(16+36*ri+6*gi+bi), dr*dr+dg*dg+db*db
	k := min(max(((r+g+b)/3-8+5)/10, 0), 23)
	gv := 8 + k*10
	dr, dg, db = r-gv, g-gv, b-gv
	if d := dr*dr + dg*dg + db*db; d < bestD {
		best = int16(232 + k)
	}
	return best
}

func shadeColor(c int16, bold bool, keep float64, defRGB [3]int) int16 {
	var r, g, b int
	if c < 0 {
		r, g, b = defRGB[0], defRGB[1], defRGB[2]
	} else {
		if c < 8 && bold {
			c += 8
		}
		r, g, b = colorRGB(c)
	}
	return nearest256(int(float64(r)*keep), int(float64(g)*keep), int(float64(b)*keep))
}

func shadeStyle(id uint32, amt float64) uint32 {
	if amt <= 0 {
		return id
	}
	if amt > 1 {
		amt = 1
	}
	q := int(amt*100 + 0.5)
	if q == 0 {
		return id
	}
	key := uint64(id)<<8 | uint64(q)
	if outID, ok := shadeCache[key]; ok {
		return outID
	}
	m := styleMeta[id]
	if m.attr&16 != 0 {
		m.fg, m.bg = m.bg, m.fg
		if m.fg < 0 {
			m.fg = 7
		}
		if m.bg < 0 {
			m.bg = 0
		}
		m.attr &^= 16
	}
	keep := 1 - float64(q)/100
	fgDef := [3]int{224, 224, 224}
	if m.attr&1 != 0 {
		fgDef = [3]int{255, 255, 255}
	}
	fg := shadeColor(m.fg, m.attr&1 != 0, keep, fgDef)
	bg := shadeColor(m.bg, false, keep, [3]int{0, 0, 0})
	var w []string
	for _, a := range []struct {
		bit  uint8
		name string
	}{{2, "dim"}, {4, "italic"}, {8, "ul"}} {
		if m.attr&a.bit != 0 {
			w = append(w, a.name)
		}
	}
	w = append(w, "c"+strconv.Itoa(int(fg)), "on_c"+strconv.Itoa(int(bg)))
	outID := style(strings.Join(w, " "))
	shadeCache[key] = outID
	return outID
}

func ensure() {
	if len(back) == cols*rows {
		return
	}
	back, front = make([]cell, cols*rows), make([]cell, cols*rows)
	for i := range back {
		back[i] = cell{' ', 0}
	}
}

func putText(r, c int, s string, st uint32) {
	ensure()
	if r < 0 || r >= rows {
		return
	}
	for _, ch := range s {
		if c >= cols {
			break
		}
		if ch < 32 {
			ch = ' '
		}
		if c >= 0 {
			back[r*cols+c] = cell{ch, st}
		}
		c++
	}
}

func fillRect(r, c, h, w int, st uint32) {
	ensure()
	if w <= 0 || h <= 0 {
		return
	}
	sp := strings.Repeat(" ", w)
	for i := 0; i < h; i++ {
		putText(r+i, c, sp, st)
	}
}

func drawBox(r, c, h, w int, st uint32) {
	if h < 2 || w < 2 {
		return
	}
	putText(r, c, "┌"+strings.Repeat("─", w-2)+"┐", st)
	for i := 1; i < h-1; i++ {
		putText(r+i, c, "│", st)
		putText(r+i, c+w-1, "│", st)
	}
	putText(r+h-1, c, "└"+strings.Repeat("─", w-2)+"┘", st)
}

func shadeRect(r, c, h, w int, amt float64) {
	ensure()
	if h <= 0 || w <= 0 {
		return
	}
	r0, r1 := max(0, r), min(rows, r+h)
	c0, c1 := max(0, c), min(cols, c+w)
	for y := r0; y < r1; y++ {
		for x := c0; x < c1; x++ {
			i := y*cols + x
			back[i].s = shadeStyle(back[i].s, amt)
		}
	}
}

func cls() {
	ensure()
	for i := range back {
		back[i] = cell{' ', 0}
	}
}

func setCurs(r, c int) {
	curR, curC = r, c
}

func hideCurs() {
	curR = -1
}

func flush() {
	ensure()
	var b strings.Builder
	cur, pr, pc := ^uint32(0), -1, -1
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			i := r*cols + c
			if back[i] == front[i] {
				continue
			}
			if r != pr || c != pc {
				fmt.Fprintf(&b, "\x1b[%d;%dH", r+1, c+1)
			}
			if back[i].s != cur {
				b.WriteString(styles[back[i].s])
				cur = back[i].s
			}
			b.WriteRune(back[i].r)
			pr, pc = r, c+1
		}
	}
	b.WriteString("\x1b[0m")
	if curR >= 0 {
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[?25h", curR+1, curC+1)
	} else {
		b.WriteString("\x1b[?25l")
	}
	copy(front, back)
	io.WriteString(out, b.String())
	if afterFlush != nil {
		afterFlush()
	}
}

func stty(a ...string) string {
	if in != io.Reader(os.Stdin) {
		return ""
	}
	c := exec.Command("stty", a...)
	c.Stdin = os.Stdin
	b, _ := c.Output()
	return strings.TrimSpace(string(b))
}

const (
	kittyEnter = "\x1b[>26u"
	kittyLeave = "\x1b[<u"
	enterSeq   = "\x1b[?1049h\x1b[?25l\x1b[?1000h\x1b[?1006h" + kittyEnter
	leaveUISeq = "\x1b[?1006l\x1b[?1002l\x1b[?1000l\x1b[?25h\x1b[?1049l"
	leaveSeq   = kittyLeave + leaveUISeq
)

var dragOn bool

func enter() string {
	if dragOn {
		return enterSeq + "\x1b[?1002h"
	}
	return enterSeq
}

func setDrag(on bool) {
	dragOn = on
	if rawOn {
		if dragOn {
			io.WriteString(out, "\x1b[?1002h")
		} else {
			io.WriteString(out, "\x1b[?1002l\x1b[?1000h")
		}
	}
}

func updateSize() {
	if ss != nil {
		rows, cols = ss.size()
		return
	}
	if in == io.Reader(os.Stdin) {
		var ws [4]uint16
		if err := ioctl(os.Stdin, syscall.TIOCGWINSZ, &ws); err == nil && ws[0] > 0 && ws[1] > 0 {
			rows, cols = int(ws[0]), int(ws[1])
			return
		}
	}
	var r, c int
	if n, _ := fmt.Sscanf(stty("size"), "%d %d", &r, &c); n == 2 && r > 0 && c > 0 {
		rows, cols = r, c
	}
}

func tty(on bool) {
	if on == rawOn {
		return
	}
	rawOn = on
	if !on {
		if ss == nil {
			io.WriteString(out, leaveSeq)
		}
		if savedTTY != "" {
			stty(savedTTY)
		}
		return
	}
	savedTTY = stty("-g")
	stty("raw", "-echo")
	if ss == nil {
		io.WriteString(out, enter())
	}
	updateSize()
	back, front = nil, nil
	if in == io.Reader(os.Stdin) {
		sigOnce.Do(func() {
			w := make(chan os.Signal, 1)
			signal.Notify(w, syscall.SIGWINCH)
			go func() {
				for range w {
					select {
					case keys <- "resize":
					default:
					}
				}
			}()
			q := make(chan os.Signal, 1)
			signal.Notify(q, syscall.SIGTERM, syscall.SIGHUP)
			go func() {
				<-q
				tty(false)
				os.Exit(143)
			}()
		})
	}
}

// decode splits raw terminal bytes into key names. Mouse events come as "\x00name;row;col".
func decode(b []byte) (ks []string) {
	decodeMu.Lock()
	defer decodeMu.Unlock()
	if len(b) > 0 {
		decodeBuf = append(decodeBuf, b...)
		decodeAt = time.Now()
	}
	for len(decodeBuf) > 0 {
		k, n, incomplete := decodeKey(decodeBuf)
		if incomplete {
			break
		}
		if n <= 0 {
			break
		}
		if strings.HasPrefix(k, "\x00text;") {
			for _, r := range strings.TrimPrefix(k, "\x00text;") {
				ks = append(ks, string(r))
			}
		} else if k != "" {
			ks = append(ks, k)
		}
		decodeBuf = decodeBuf[n:]
	}
	if len(decodeBuf) == 0 {
		decodeAt = time.Time{}
	}
	return
}

func decodeKey(b []byte) (string, int, bool) {
	c := b[0]
	switch {
	case c == 27:
		if len(b) == 1 {
			return "", 0, true
		}
		if b[1] == '[' || b[1] == 'O' {
			k, n := escKey(b)
			return k, n, n == 0
		}
		if !utf8.FullRune(b[1:]) {
			return "", 0, true
		}
		r, n := utf8.DecodeRune(b[1:])
		if nm, ok := map[rune]string{13: "enter", 10: "enter", 9: "tab", 127: "bs", 8: "bs", 27: "esc"}[r]; ok {
			return "alt-" + nm, 1 + n, false
		}
		return "alt-" + string(r), 1 + n, false
	case c == 13 || c == 10:
		return "enter", 1, false
	case c == 9:
		return "tab", 1, false
	case c == 127 || c == 8:
		return "bs", 1, false
	case c == 0:
		return "ctrl-space", 1, false
	case c < 32:
		return "ctrl-" + string(rune('a'+c-1)), 1, false
	default:
		if !utf8.FullRune(b) {
			return "", 0, true
		}
		r, n := utf8.DecodeRune(b)
		return string(r), n, false
	}
}

func flushDecode() (string, bool) {
	decodeMu.Lock()
	defer decodeMu.Unlock()
	if len(decodeBuf) == 0 || time.Since(decodeAt) < 60*time.Millisecond {
		return "", false
	}
	if len(decodeBuf) == 1 && decodeBuf[0] == 27 {
		decodeBuf = nil
		decodeAt = time.Time{}
		return "esc", true
	}
	decodeBuf = nil
	decodeAt = time.Time{}
	return "", false
}

var (
	csiBase  = map[byte]string{'A': "up", 'B': "down", 'C': "right", 'D': "left", 'H': "home", 'F': "end", 'Z': "shift-tab", 'P': "f1", 'Q': "f2", 'R': "f3", 'S': "f4"}
	csiTilde = map[string]string{"1": "home", "2": "ins", "11": "f1", "12": "f2", "13": "f3", "14": "f4", "3": "del", "4": "end", "5": "pgup", "6": "pgdn", "15": "f5", "17": "f6", "18": "f7", "19": "f8", "20": "f9", "21": "f10", "23": "f11", "24": "f12"}
)

func escKey(b []byte) (string, int) {
	if len(b) == 1 {
		return "", 0
	}
	if b[1] != '[' && b[1] != 'O' {
		r, n := utf8.DecodeRune(b[1:])
		if nm, ok := map[rune]string{13: "enter", 10: "enter", 9: "tab", 127: "bs", 8: "bs", 27: "esc"}[r]; ok {
			return "alt-" + nm, 1 + n
		}
		return "alt-" + string(r), 1 + n
	}
	j := 2
	for j < len(b) && b[j] >= 0x30 && b[j] <= 0x3f {
		j++
	}
	if j >= len(b) {
		return "", 0
	}
	par, fin := string(b[2:j]), b[j]
	n := j + 1
	if len(par) > 0 && par[0] == '<' { // SGR mouse: <button;x;y M|m
		f := strings.Split(par[1:], ";")
		if len(f) != 3 || (fin != 'M' && !(fin == 'm' && dragOn)) {
			return "", n
		}
		bt, _ := strconv.Atoi(f[0])
		x, _ := strconv.Atoi(f[1])
		y, _ := strconv.Atoi(f[2])
		name := ""
		switch {
		case fin == 'm':
			name = "release"
		case bt&64 != 0 && bt&1 == 0:
			name = "wheelup"
		case bt&64 != 0:
			name = "wheeldown"
		case bt&32 != 0:
			if dragOn {
				name = "drag"
			}
		case bt&3 == 0:
			name = "click"
		case bt&3 == 2:
			name = "rclick"
		}
		if name == "" {
			return "", n
		}
		return fmt.Sprintf("\x00%s;%d;%d", name, y-1, x-1), n
	}
	ps := strings.Split(par, ";")
	mod, event := keyModifiers(ps)
	if event == 3 && fin != 'u' {
		return "", n
	}
	if fin == 'u' {
		return kittyKey(par), n
	}
	if fin == '~' && len(ps) >= 3 && ps[0] == "27" && ps[2] == "27" {
		return mod + "esc", n
	}
	name := csiBase[fin]
	if fin == '~' {
		name = csiTilde[ps[0]]
	}
	if name == "" {
		return "", n
	}
	return mod + name, n
}

func keyModifiers(params []string) (string, int) {
	if len(params) < 2 {
		return "", 1
	}
	fields := strings.Split(params[1], ":")
	mods := 0
	if fields[0] != "" {
		mods = atoi(fields[0]) - 1
	}
	event := 1
	if len(fields) > 1 {
		event = atoi(fields[1])
	}
	prefix := ""
	if mods&1 != 0 {
		prefix += "shift-"
	}
	if mods&2 != 0 {
		prefix += "alt-"
	}
	if mods&4 != 0 {
		prefix += "ctrl-"
	}
	return prefix, event
}

func kittyKey(params string) string {
	fields := strings.Split(params, ";")
	keyFields := strings.Split(fields[0], ":")
	code, err := strconv.Atoi(keyFields[0])
	if err != nil {
		return ""
	}
	_, event := keyModifiers(fields)
	if event == 3 {
		return ""
	}
	if code >= 57441 && code <= 57452 {
		return ""
	}
	mods := 0
	if len(fields) > 1 {
		modFields := strings.Split(fields[1], ":")
		if modFields[0] != "" {
			mods = atoi(modFields[0]) - 1
		}
	}
	text := ""
	if len(fields) > 2 {
		var b strings.Builder
		for _, part := range strings.Split(fields[2], ":") {
			if n, e := strconv.Atoi(part); e == nil && utf8.ValidRune(rune(n)) {
				b.WriteRune(rune(n))
			}
		}
		text = b.String()
	}
	if text != "" && mods&6 == 0 {
		return "\x00text;" + text
	}
	if code == 0 {
		return ""
	}
	name := map[int]string{
		27: "esc", 13: "enter", 9: "tab", 127: "bs",
		2: "ins", 3: "del", 5: "pgup", 6: "pgdn",
	}[code]
	if code >= 57364 && code <= 57375 {
		name = fmt.Sprintf("f%d", code-57363)
	}
	if name == "" {
		if code >= 57344 && code <= 63743 {
			return ""
		}
		if code == 32 && mods&4 != 0 {
			return "ctrl-space"
		}
		if code > 0 && code < 32 {
			name = "ctrl-" + string(rune('a'+code-1))
		} else if utf8.ValidRune(rune(code)) {
			name = string(rune(code))
		} else {
			return ""
		}
		if mods&4 != 0 && !strings.HasPrefix(name, "ctrl-") {
			name = "ctrl-" + strings.ToLower(name)
			mods &^= 4
		}
		if mods&2 != 0 && !strings.HasPrefix(name, "ctrl-") {
			name = "alt-" + name
			mods &^= 2
		}
	}
	prefix, _ := keyModifiers([]string{"", strconv.Itoa(mods + 1)})
	return prefix + name
}

func want() {
	if len(keys) == 0 && !eof.Load() && inflight.CompareAndSwap(false, true) {
		go func() {
			buf := make([]byte, 256)
			n, err := in.Read(buf)
			ks := decode(buf[:n])
			for len(ks) == 0 && err == nil {
				n, err = in.Read(buf)
				ks = decode(buf[:n])
			}
			for _, k := range ks {
				keys <- k
			}
			if err != nil {
				eof.Store(true)
				keys <- "eof"
			}
			inflight.Store(false)
		}()
	}
}

func handleKey(k string) string {
	switch {
	case k == "resize":
		updateSize()
	case k == "attach":
		io.WriteString(out, enter())
		back, front, curR = nil, nil, -1
		updateSize()
		return "resize"
	case k == "quit":
		eof.Store(true)
		return "eof"
	case strings.HasPrefix(k, "\x00"):
		f := strings.Split(k[1:], ";")
		mouseR, _ = strconv.Atoi(f[1])
		mouseC, _ = strconv.Atoi(f[2])
		return f[0]
	}
	return k
}

func inkey(ms int) (string, bool) {
	var poll time.Time
	if ms >= 0 {
		poll = time.Now().Add(time.Duration(ms) * time.Millisecond)
	}
	for {
		select {
		case k := <-keys:
			if result, ok := inputKey(k); ok {
				return result, true
			}
			continue
		default:
		}
		if eof.Load() {
			return "eof", true
		}
		want()
		var tc <-chan time.Time
		var timer *time.Timer
		if ms >= 0 {
			wait := time.Until(poll)
			if wait < 0 {
				wait = 0
			}
			timer = time.NewTimer(wait)
			tc = timer.C
		}
		select {
		case k := <-keys:
			if timer != nil {
				timer.Stop()
			}
			if result, ok := inputKey(k); ok {
				return result, true
			}
		case <-tc:
			if timer != nil {
				timer.Stop()
			}
			if ms >= 0 && !time.Now().Before(poll) {
				if k, ok := flushDecode(); ok {
					return inputKey(k)
				}
				return "", false
			}
		}
	}
}

func inputKey(k string) (string, bool) {
	return handleKey(k), true
}
