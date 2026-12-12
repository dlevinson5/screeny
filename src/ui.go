package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ver      = "1.0"
	buildNum = 1001
)

var (
	fa = [6]string{"╔", "═", "╗", "║", "╚", "╝"}
	fi = [6]string{"┌", "─", "┐", "│", "└", "┘"}
	mn = []string{"Screen", "Window", "Edit", "Options", "Help"}
)

type menuItem struct {
	label  string
	action string
	key    string
}

var mi = [][]menuItem{
	{
		{"New window", "new", "F2"},
		{"New window running...", "newcmd", ""},
		{"Rename window...", "rename", "F6"},
		{"Kill window", "kill", "C-a k"},
		{"-", "", ""},
		{"Detach (keeps running)", "detach", "F12"},
		{"Quit session", "quit", "C-a Q"},
	},
	{
		{"Next window", "next", "F4"},
		{"Previous window", "prev", "F3"},
		{"Last used window", "other", "C-a C-a"},
		{"Select window...", "list", "F5"},
		{"Sessions...", "sessions", ""},
		{"-", "", ""},
		{"Tile in a grid", "tile", "F9"},
		{"Tile stacked", "tileh", "C-a S"},
		{"Tile side by side", "tilev", "C-a |"},
		{"Cascade", "cascade", ""},
		{"Zoom / restore", "zoom", "F11"},
		{"Move / resize with keys", "move", "C-a m"},
	},
	{
		{"Scrollback / copy mode", "copy", "F7"},
		{"Paste", "paste", "F8"},
		{"Save screen to file", "hardcopy", "C-a h"},
		{"Clear screen", "clear", "C-a C"},
		{"Send Ctrl-A", "sendctl", "C-a a"},
	},
	{
		{"Monitor background output", "monitor", "C-a M"},
		{"Redraw screen", "redraw", "C-a l"},
		{"Command line...", "cmd", "C-a :"},
		{"Window info", "info", "C-a i"},
	},
	{
		{"Help: keys and mouse", "help", "F1"},
		{"About", "about", "C-a v"},
	},
}

var bb = [][3]string{
	{"F1", "Help", "help"},
	{"F2", "New", "new"},
	{"F3", "Prev", "prev"},
	{"F4", "Next", "next"},
	{"F5", "List", "list"},
	{"F6", "Name", "rename"},
	{"F7", "Copy", "copy"},
	{"F8", "Paste", "paste"},
	{"F9", "Tile", "tile"},
	{"F10", "Menu", "menu"},
	{"F12", "Det", "detach"},
}

var fkMap = map[string]string{
	"f1": "help", "f2": "new", "f3": "prev", "f4": "next",
	"f5": "list", "f6": "rename", "f7": "copy", "f8": "paste",
	"f9": "tile", "f10": "menu", "f11": "zoom", "f12": "detach",
}

var pkMap = map[string]string{
	"c": "new", "ctrl-c": "new",
	"n": "next", "ctrl-n": "next", " ": "next", "tab": "next",
	"p": "prev", "ctrl-p": "prev", "bs": "prev",
	"ctrl-a": "other", "a": "sendctl",
	"\"": "list", "w": "list", "ctrl-w": "list",
	"d": "detach", "ctrl-d": "detach",
	"k": "kill", "ctrl-k": "kill",
	"A": "rename",
	"[": "copy", "esc": "copy",
	"]": "paste",
	"h": "hardcopy",
	"l": "redraw", "ctrl-l": "redraw",
	"M": "monitor", "?": "help", "v": "about", ":": "cmd",
	"S": "tileh", "|": "tilev", "T": "tile", "Z": "zoom",
	"i": "info", "C": "clear", "m": "move", "Q": "quit", "\\": "quit",
}

var cmMap = map[string]string{
	"detach": "detach", "quit": "quit", "kill": "kill",
	"next": "next", "prev": "prev", "other": "other",
	"windows": "list", "select": "list", "split": "tileh",
	"tile": "tile", "cascade": "cascade", "zoom": "zoom",
	"copy": "copy", "paste": "paste", "redisplay": "redraw",
	"monitor": "monitor", "help": "help", "info": "info",
	"clear": "clear", "version": "about", "hardcopy": "hardcopy",
	"move": "move",
}

var helpLines = []string{
	"  SCREENY: Turbo Vision 2.0 / Borland C++ style terminal multiplexer",
	"",
	"  MOUSE",
	"    Click a window             bring it to the front",
	"    Drag a title bar           move the window",
	"    Drag any edge or └─ / ─┘   resize the window (even from full screen)",
	"    [■] in the title bar       close the window       [↑]/[↕] zoom or restore",
	"    Wheel over a window        scroll back through its history",
	"    Click a tab (bottom)       switch window",
	"    Click the top bar          open a menu       Click the status line: run it",
	"",
	"  KEYS (no prefix needed)",
	"    F1 help    F2 new window   F3 previous   F4 next   F5 window list",
	"    F6 rename  F7 scrollback and copy   F8 paste   F9 tile   F10 menu",
	"    F11 zoom or restore        F12 detach (everything keeps running)",
	"",
	"  SCREEN KEYS (press Ctrl-A, then)",
	"    c new   n next   p previous   a send Ctrl-A   Ctrl-A last window",
	"    0-9 go to window   \" list   A rename   k kill   d detach   Q quit",
	"    [ scrollback and copy   ] paste   h save to file   l redraw   M monitor",
	"    : command line   S stack   | side by side   T tile   Z zoom   m move/resize",
	"    Ctrl-A then an F-key sends that F-key to the program in the window",
	"",
	"  COPY MODE (F7 or C-a [)",
	"    arrows pgup pgdn g G move   Space marks, Space again copies",
	"    drag with the mouse to select and copy     / search   n next   Esc leave",
	"",
	"  FROM THE SHELL",
	"    screeny [-S name] [-dm] [-n] [command]   start (-dm detached, -n no session)",
	"    screeny -ls   list sessions       screeny -r [name]   reattach",
}

type window struct {
	id, n      int
	r, c, h, w int
	ti, nm     string
	off        int
	fl, zm     bool
	sr         [4]int
	rt         int64
}

type dragState struct {
	v          *window
	mode       string
	dr, dc, dl int
	ew, el, eh bool
}

type tabSpan struct {
	x0, x1 int
	num    int
}

type btnSpan struct {
	x0, x1 int
	act    string
}

var (
	W     []*window
	LAST  = -1
	MON   = true
	PFX   = false
	MSG   = ""
	MT    int64
	PB    = ""
	SS    = ""
	DRG   *dragState
	TB    []tabSpan
	SB    []btnSpan
	NM    = "screeny"
	LT    int64
	DIRTY = true
	MO    = -1
	MX    = calcMX()
	KMV   = -1
)

func calcMX() []int {
	r := make([]int, 0, len(mn))
	x := 1
	for _, nm := range mn {
		r = append(r, x)
		x += runeLen(nm) + 3
	}
	return r
}

func resetUI() {
	W = nil
	LAST = -1
	MON = true
	PFX = false
	MSG = ""
	MT = 0
	PB = ""
	SS = ""
	DRG = nil
	TB = nil
	SB = nil
	NM = "screeny"
	LT = 0
	DIRTY = true
	MO = -1
	MX = calcMX()
	KMV = -1
}

func nowMS() int64 {
	return time.Now().UnixMilli()
}

func say(t string) {
	MSG = t
	MT = nowMS() + 2500
}

func wtitle(v *window) string {
	if v.ti != "" {
		return v.ti
	}
	i := ptyGetInfo(v.id)
	if i.title != "" {
		return i.title
	}
	return v.nm
}

func defrect(k int) [4]int {
	hh := rows - 3
	h := min(max(8, (hh*3)/4), hh)
	w := min(max(24, (cols*3)/4), cols)
	m := k % 6
	return [4]int{min(1+m, 1+hh-h), min(m*3, cols-w), h, w}
}

func fitpty(x *window) {
	i := ptyGetInfo(x.id)
	if i.rows != x.h-2 || i.cols != x.w-2 {
		x.rt = nowMS()
		ptySize(x.id, x.h-2, x.w-2)
	}
}

func findWin(n int) *window {
	for _, w := range W {
		if w.n == n {
			return w
		}
	}
	return nil
}

func sortedWins() []*window {
	ws := make([]*window, len(W))
	copy(ws, W)
	sort.Slice(ws, func(i, j int) bool { return ws[i].n < ws[j].n })
	return ws
}

func newwin(cmd string) {
	nn := 0
	for findWin(nn) != nil {
		nn++
	}
	g := defrect(nn)
	first := len(W) == 0
	if first {
		g = [4]int{1, 0, rows - 3, cols}
	}
	id, err := ptyOpen(g[2]-2, g[3]-2, cmd)
	if err != nil {
		say(fmt.Sprintf("Cannot start: %v", err))
		return
	}
	nm := filepath.Base(os.Getenv("SHELL"))
	if nm == "" || nm == "." || nm == "/" {
		nm = "sh"
	}
	if cmd != "" {
		if fs := strings.Fields(cmd); len(fs) > 0 {
			nm = fs[0]
		}
	}
	v := &window{
		id: id,
		n:  nn,
		r:  g[0],
		c:  g[1],
		h:  g[2],
		w:  g[3],
		nm: nm,
		zm: first,
		sr: defrect(nn),
		rt: nowMS(),
	}
	focus(v)
}

func focus(x *window) {
	if len(W) > 0 && W[len(W)-1].n != x.n {
		LAST = W[len(W)-1].n
	}
	nw := make([]*window, 0, len(W)+1)
	for _, w := range W {
		if w.n != x.n {
			nw = append(nw, w)
		}
	}
	nw = append(nw, x)
	W = nw
	x.fl = false
}

func selnum(n int) {
	if x := findWin(n); x != nil {
		focus(x)
	} else {
		say(fmt.Sprintf("No window %d", n))
	}
}

func cyc(d int) {
	ws := sortedWins()
	if len(ws) < 2 {
		return
	}
	at := 0
	topN := W[len(W)-1].n
	for j, x := range ws {
		if x.n == topN {
			at = j
		}
	}
	focus(ws[(at+d+len(ws))%len(ws)])
}

func closewin(x *window, why string) {
	ptyKill(x.id)
	nw := make([]*window, 0, len(W))
	for _, w := range W {
		if w.n != x.n {
			nw = append(nw, w)
		}
	}
	W = nw
	if LAST == x.n {
		LAST = -1
	}
	if len(W) == 0 {
		panic(exitErr(0))
	}
	say(fmt.Sprintf("Window %d %s", x.n, why))
}

func pumpall() int {
	tot := 0
	var dead []*window
	for _, x := range W {
		n, alive := ptyPump(x.id)
		if !alive {
			dead = append(dead, x)
		} else {
			tot += n
			i := ptyGetInfo(x.id)
			topN := W[len(W)-1].n
			if n > 0 && x.n != topN && MON && nowMS()-x.rt > 700 {
				x.fl = true
			}
			if i.bell && x.n != topN {
				x.fl = true
				say(fmt.Sprintf("Bell in window %d", x.n))
			}
		}
	}
	for _, x := range dead {
		closewin(x, "terminated")
	}
	return tot
}

func relayout() {
	hh := rows - 3
	for _, x := range W {
		if x.zm {
			x.r = 1
			x.c = 0
			x.h = hh
			x.w = cols
		} else {
			x.w = min(x.w, cols)
			x.h = min(x.h, hh)
			x.c = max(0, min(x.c, cols-x.w))
			x.r = max(1, min(x.r, 1+hh-x.h))
		}
		fitpty(x)
	}
}

func zoomx(x *window) {
	if x.zm {
		x.r, x.c, x.h, x.w = x.sr[0], x.sr[1], x.sr[2], x.sr[3]
		x.zm = false
	} else {
		x.sr = [4]int{x.r, x.c, x.h, x.w}
		x.zm = true
	}
	relayout()
}

func tile(mode int) {
	ws := sortedWins()
	n := len(ws)
	if n == 0 {
		return
	}
	hh := rows - 3
	nc := 1
	if mode == 2 {
		nc = n
	} else if mode == 0 {
		for nc*nc < n {
			nc++
		}
	}
	nr := (n + nc - 1) / nc
	for i, x := range ws {
		ri := i / nc
		ci := i % nc
		inrow := nc
		if ri == nr-1 {
			inrow = n - ri*nc
		}
		x.r = 1 + (ri*hh)/nr
		x.h = 1 + ((ri+1)*hh)/nr - x.r
		x.c = (ci * cols) / inrow
		x.w = ((ci+1)*cols)/inrow - x.c
		x.zm = false
	}
	relayout()
}

func cascade() {
	ws := sortedWins()
	for i, x := range ws {
		g := defrect(i)
		x.r, x.c, x.h, x.w = g[0], g[1], g[2], g[3]
		x.zm = false
	}
	relayout()
}

func shadow(r, c, h, w, maxr int) {
	rh := max(0, min(h-1, maxr-r))
	if rh > 0 {
		shadeRect(r+1, c+w, rh, 2, 0.5)
	}
	if r+h <= maxr {
		shadeRect(r+h, c+2, 1, w, 0.5)
	}
}

func drawwin(v *window, hot bool) {
	hh := rows - 3
	w := v.w
	h := v.h
	shadow(v.r, v.c, h, w, hh)
	fillRect(v.r+1, v.c+1, h-2, w-2, style("bold yellow on_blue"))
	ptyShow(v.id, v.r+1, v.c+1, h-2, w-2, v.off)
	dragging := (DRG != nil && DRG.v.n == v.n) || KMV == v.n
	f := fi
	fst := style("c7 on_blue")
	ist := style("c7 on_blue")
	if dragging {
		f = fi
		fst = style("bold green on_blue")
		ist = style("bold green on_blue")
	} else if hot {
		f = fa
		fst = style("bold white on_blue")
		ist = style("bold green on_blue")
	}
	putText(v.r, v.c, f[0]+strings.Repeat(f[1], max(0, w-2))+f[2], fst)
	ti := fmt.Sprintf(" %s ", wtitle(v))
	if v.off > 0 {
		ti = fmt.Sprintf(" %s [history -%d] ", wtitle(v), v.off)
	}
	if w >= 16 {
		maxw := w - 15
		if runeLen(ti) > maxw {
			ti = runeSlice(ti, 0, maxw)
		}
		tx := v.c + (w-runeLen(ti))/2
		putText(v.r, tx, ti, fst)
	} else {
		ti = runeSlice(fmt.Sprintf(" %d ", v.n), 0, max(0, w-2))
		putText(v.r, v.c+1, ti, fst)
	}
	if w >= 16 {
		putText(v.r, v.c+w-7, strconv.Itoa(v.n), fst)
	}
	if hot && w >= 12 {
		putText(v.r, v.c+2, "[", fst)
		putText(v.r, v.c+3, "■", ist)
		putText(v.r, v.c+4, "]", fst)
		zi := "↑"
		if v.zm {
			zi = "↕"
		}
		putText(v.r, v.c+w-5, "[", fst)
		putText(v.r, v.c+w-4, zi, ist)
		putText(v.r, v.c+w-3, "]", fst)
	}
	for i := 0; i < h-2; i++ {
		putText(v.r+1+i, v.c, f[3], fst)
		putText(v.r+1+i, v.c+w-1, f[3], fst)
	}
	putText(v.r+h-1, v.c, f[4]+strings.Repeat(f[1], max(0, w-2))+f[5], fst)
	if hot && w >= 6 {
		putText(v.r+h-1, v.c, "└─", ist)
		putText(v.r+h-1, v.c+w-2, "─┘", ist)
	}
	if hot && MO < 0 {
		i := ptyGetInfo(v.id)
		if i.curs && v.off == 0 {
			setCurs(v.r+1+min(i.cy, h-3), v.c+1+min(i.cx, w-3))
		}
	}
}

func draw() {
	cls()
	hideCurs()
	deskSt := style("blue on_c7")
	stipple := strings.Repeat("░", max(0, cols))
	for r := 0; r < rows-3; r++ {
		putText(r+1, 0, stipple, deskSt)
	}
	barSt := style("black on_c7")
	fillRect(0, 0, 1, cols, barSt)
	for i, nm := range mn {
		s := " " + nm + " "
		if i == MO {
			putText(0, MX[i], s, style("black on_green"))
		} else {
			putText(0, MX[i], s, barSt)
		}
	}
	tm := time.Now().Format("15:04")
	tx := fmt.Sprintf(" %s  %s ", NM, tm)
	putText(0, cols-runeLen(tx), tx, barSt)

	fillRect(rows-2, 0, 1, cols, style("black on_cyan"))
	TB = nil
	x := 1
	cur := W[len(W)-1].n
	for _, v := range sortedWins() {
		mk := " "
		if v.fl {
			mk = "!"
		} else if v.n == cur {
			mk = "*"
		}
		s := fmt.Sprintf(" %d%s%s ", v.n, mk, wtitle(v))
		s = runeSlice(s, 0, min(runeLen(s), 24))
		st := style("black on_cyan")
		if v.n == cur {
			st = style("bold white on_blue")
		} else if v.fl {
			st = style("bold yellow on_red")
		}
		putText(rows-2, x, s, st)
		slen := runeLen(s)
		TB = append(TB, tabSpan{x0: x, x1: x + slen, num: v.n})
		x += slen + 1
	}
	for _, v := range W {
		drawwin(v, v.n == cur)
	}
	sr := rows - 1
	if MSG != "" {
		putText(sr, 0, runePad(" "+MSG, cols), style("bold yellow on_red"))
	} else if PFX {
		putText(sr, 0, runePad(" Ctrl-A:  c new   n next   p prev   0-9 window   d detach   k kill   [ copy   ] paste   ? help   Esc cancel", cols), style("black on_green"))
	} else {
		fillRect(sr, 0, 1, cols, barSt)
		SB = nil
		sx := 1
		sp := 0
		if cols >= 90 {
			sp = 1
		}
		gap := 1
		if cols >= 100 {
			gap = 2
		}
		keySt := style("red on_c7")
		for _, b := range bb {
			klen := runeLen(b[0])
			llen := runeLen(b[1])
			tw := klen + sp + llen
			if sx+tw > cols {
				break
			}
			putText(sr, sx, b[0], keySt)
			putText(sr, sx+klen+sp, b[1], barSt)
			SB = append(SB, btnSpan{x0: sx, x1: sx + tw, act: b[2]})
			sx += tw + gap
		}
	}
}

func menuat(c int) int {
	for i, nm := range mn {
		if c >= MX[i] && c < MX[i]+runeLen(nm)+2 {
			return i
		}
	}
	return -1
}

func mlabel(it menuItem) string {
	if it.action == "monitor" {
		if MON {
			return "[x] " + it.label
		}
		return "[ ] " + it.label
	}
	return it.label
}

func domenu(start int) string {
	miIdx := start
	ii := 0
	var ct int64
	goRun := false
	for {
		MO = miIdx
		pumpall()
		draw()
		its := mi[miIdx]
		mw := 0
		for _, it := range its {
			mw = max(mw, runeLen(mlabel(it))+runeLen(it.key))
		}
		mw += 8
		mc := min(MX[miIdx], cols-mw-2)
		mc = max(0, mc)
		shadow(1, mc, len(its)+2, mw, rows-1)
		fillRect(1, mc, len(its)+2, mw, style("black on_c7"))
		drawBox(1, mc+1, len(its)+2, mw-2, style("black on_c7"))
		for i, it := range its {
			if it.label == "-" {
				putText(2+i, mc+1, "├"+strings.Repeat("─", max(0, mw-4))+"┤", style("black on_c7"))
			} else {
				st := style("black on_c7")
				if i == ii {
					st = style("black on_green")
				}
				lb := mlabel(it)
				putText(2+i, mc+2, runePad(" "+lb, mw-4), st)
				if it.key != "" {
					putText(2+i, mc+mw-runeLen(it.key)-3, it.key, st)
				}
			}
		}
		hideCurs()
		flush()
		if goRun {
			if dt := nowMS() - ct; dt < 90 {
				time.Sleep(time.Duration(90-dt) * time.Millisecond)
			}
			MO = -1
			return its[ii].action
		}
		k, ok := inkey(100)
		if !ok {
			continue
		}
		if k == "eof" {
			MO = -1
			return ""
		}
		switch k {
		case "esc", "f10":
			MO = -1
			return ""
		case "left":
			miIdx = (miIdx + len(mn) - 1) % len(mn)
			ii = 0
			ct = 0
		case "right":
			miIdx = (miIdx + 1) % len(mn)
			ii = 0
			ct = 0
		case "up", "down":
			dir := 1
			if k == "up" {
				dir = -1
			}
			for range its {
				ii = (ii + dir + len(its)) % len(its)
				if its[ii].label != "-" {
					break
				}
			}
			ct = 0
		case "enter":
			MO = -1
			return its[ii].action
		case "click", "drag":
			at := menuat(mouseC)
			if mouseR == 0 && at >= 0 {
				if miIdx != at {
					miIdx = at
					ii = 0
					ct = 0
				}
			} else if mouseR >= 2 && mouseR < 2+len(its) && mouseC >= mc+1 && mouseC < mc+mw-1 {
				j := mouseR - 2
				if its[j].label != "-" {
					if ii != j || ct == 0 {
						ii = j
						ct = nowMS()
					}
				}
			} else if k == "click" {
				MO = -1
				return ""
			}
		case "release":
			at := menuat(mouseC)
			if mouseR == 0 && at >= 0 {
				continue
			} else if mouseR >= 2 && mouseR < 2+len(its) && mouseC >= mc+1 && mouseC < mc+mw-1 {
				j := mouseR - 2
				if its[j].label != "-" {
					if ii != j || ct == 0 {
						ct = nowMS()
					}
					ii = j
					goRun = true
				}
			} else if mouseR >= 1 && mouseR <= 2+len(its) && mouseC >= mc && mouseC < mc+mw {
				continue
			} else {
				MO = -1
				return ""
			}
		default:
			if runeLen(k) == 1 {
				lk := strings.ToLower(k)
				for _, it := range its {
					if it.label != "-" && strings.ToLower(runeAt(it.label, 0)) == lk {
						MO = -1
						return it.action
					}
				}
			}
		}
	}
}

func panel(r, c, h, w int, ttl string) {
	shadow(r, c, h, w, rows-1)
	fillRect(r, c, h, w, style("black on_c7"))
	hd := strings.Repeat("═", max(0, w-2))
	pst := style("bold white on_c7")
	putText(r, c, "╔"+hd+"╗", pst)
	for i := 0; i < h-2; i++ {
		putText(r+1+i, c, "║", pst)
		putText(r+1+i, c+w-1, "║", pst)
	}
	putText(r+h-1, c, "╚"+hd+"╝", pst)
	putText(r, c+2, "[", pst)
	putText(r, c+3, "■", style("bold green on_c7"))
	putText(r, c+4, "]", pst)
	mt := runeSlice(" "+ttl+" ", 0, max(0, w-10))
	putText(r, c+(w-runeLen(mt))/2, mt, pst)
}

type dlgBtn struct {
	r, c, w int
	lbl     string
}

func (b dlgBtn) hit(mr, mc int) bool {
	return mr == b.r && mc >= b.c && mc < b.c+b.w
}

type btnPress struct {
	armed int
	down  bool
}

func (bp *btnPress) draw(btns []dlgBtn, selIdx int) {
	for i := range btns {
		pressed := bp.down && bp.armed == i
		btns[i].w = drawbtn(btns[i].r, btns[i].c, btns[i].lbl, selIdx == i, pressed)
	}
}

func (bp *btnPress) handleMouse(k string, btns []dlgBtn) (fired int, consumed bool) {
	switch k {
	case "click":
		for i, b := range btns {
			if b.hit(mouseR, mouseC) {
				bp.armed = i
				bp.down = true
				return -1, true
			}
		}
	case "drag":
		if bp.armed >= 0 {
			bp.down = btns[bp.armed].hit(mouseR, mouseC)
			return -1, true
		}
	case "release":
		if bp.armed >= 0 {
			idx := bp.armed
			over := btns[idx].hit(mouseR, mouseC)
			bp.armed = -1
			bp.down = false
			if over {
				return idx, true
			}
			return -1, true
		}
	}
	return -1, false
}

func drawbtn(r, c int, lbl string, def, pressed bool) int {
	s := "  " + lbl + "  "
	bw := runeLen(s)
	st := style("black on_green")
	if def {
		st = style("bold white on_green")
	}
	if pressed {
		putText(r, c, " ", style("black on_c7"))
		putText(r, c+1, s, st)
		putText(r+1, c+1, strings.Repeat(" ", bw), style("black on_c7"))
	} else {
		putText(r, c, s, st)
		putText(r, c+bw, "▄", style("black on_c7"))
		putText(r+1, c+1, strings.Repeat("▀", bw), style("black on_c7"))
	}
	return bw
}

func ask(ttl, lbl, init string) (string, bool) {
	s := init
	p := runeLen(s)
	focus := 0
	bp := btnPress{armed: -1}
	var r, c, w, iw, vo int
	var btns []dlgBtn
	render := func() {
		w = min(cols-4, max(44, runeLen(lbl)+6))
		r = rows/2 - 4
		c = (cols - w) / 2
		panel(r, c, 8, w, ttl)
		putText(r+2, c+2, runeSlice(lbl, 0, w-4), style("black on_c7"))
		iw = w - 4
		vo = max(0, p-(iw-2))
		putText(r+3, c+2, runePad(runeSlice(s, vo), iw), style("bold white on_blue"))
		if vo > 0 {
			putText(r+3, c+2, "◄", style("bold green on_blue"))
		}
		if runeLen(s)-vo > iw {
			putText(r+3, c+2+iw-1, "►", style("bold green on_blue"))
		}
		btns = []dlgBtn{
			{r: r + 5, c: c + w - 22, lbl: "OK"},
			{r: r + 5, c: c + w - 13, lbl: "Cancel"},
		}
		bp.draw(btns, focus-1)
		if focus == 0 {
			setCurs(r+3, c+2+p-vo)
		} else {
			hideCurs()
		}
		flush()
	}
	flash := func(idx int) {
		bp.armed = idx
		bp.down = true
		render()
		time.Sleep(120 * time.Millisecond)
	}
	for {
		pumpall()
		draw()
		render()
		k, ok := inkey(100)
		if !ok {
			continue
		}
		if fired, used := bp.handleMouse(k, btns); used {
			if bp.armed >= 0 {
				focus = bp.armed + 1
			}
			if fired == 0 {
				flash(0)
				return s, true
			}
			if fired == 1 {
				flash(1)
				return "", false
			}
			continue
		}
		if k == "release" || k == "drag" {
			continue
		}
		switch {
		case k == "eof" || k == "esc":
			return "", false
		case k == "tab":
			focus = (focus + 1) % 3
		case k == "shift-tab":
			focus = (focus + 2) % 3
		case k == "enter":
			if focus == 2 {
				flash(1)
				return "", false
			}
			flash(0)
			return s, true
		case k == " " && focus != 0:
			if focus == 2 {
				flash(1)
				return "", false
			}
			flash(0)
			return s, true
		case k == "click":
			if mouseR == r && mouseC >= c+2 && mouseC <= c+4 {
				return "", false
			} else if mouseR == r+3 && mouseC >= c+2 && mouseC < c+2+iw {
				focus = 0
				p = min(runeLen(s), vo+mouseC-(c+2))
			} else if mouseR < r || mouseR >= r+8 || mouseC < c || mouseC >= c+w {
				return "", false
			}
		case focus == 0 && k == "bs" && p > 0:
			s = runeSlice(s, 0, p-1) + runeSlice(s, p)
			p--
		case focus == 0 && k == "del":
			s = runeSlice(s, 0, p) + runeSlice(s, p+1)
		case k == "left":
			if focus == 0 {
				p = max(0, p-1)
			} else if focus == 2 {
				focus = 1
			}
		case k == "right":
			if focus == 0 {
				p = min(runeLen(s), p+1)
			} else if focus == 1 {
				focus = 2
			}
		case focus == 0 && (k == "home" || k == "ctrl-a"):
			p = 0
		case focus == 0 && (k == "end" || k == "ctrl-e"):
			p = runeLen(s)
		case focus == 0 && k == "ctrl-u":
			s = ""
			p = 0
		case focus == 0 && runeLen(k) == 1:
			s = runeSlice(s, 0, p) + k + runeSlice(s, p)
			p++
		}
	}
}

func yn(q string) bool {
	focus := 0
	bp := btnPress{armed: -1}
	var r, c, w int
	var btns []dlgBtn
	render := func() {
		w = min(cols-4, max(38, runeLen(q)+6))
		r = rows/2 - 3
		c = (cols - w) / 2
		panel(r, c, 7, w, "Confirm")
		putText(r+2, c+2, runeSlice(q, 0, w-4), style("black on_c7"))
		bx := c + w/2 - 9
		btns = []dlgBtn{
			{r: r + 4, c: bx, lbl: "Yes"},
			{r: r + 4, c: bx + 10, lbl: "No"},
		}
		bp.draw(btns, focus)
		hideCurs()
		flush()
	}
	flash := func(idx int) {
		bp.armed = idx
		bp.down = true
		render()
		time.Sleep(120 * time.Millisecond)
	}
	for {
		pumpall()
		draw()
		render()
		k, ok := inkey(100)
		if !ok {
			continue
		}
		if fired, used := bp.handleMouse(k, btns); used {
			if bp.armed >= 0 {
				focus = bp.armed
			}
			if fired == 0 {
				flash(0)
				return true
			}
			if fired == 1 {
				flash(1)
				return false
			}
			continue
		}
		switch k {
		case "tab", "shift-tab":
			focus = 1 - focus
		case "left":
			focus = 0
		case "right":
			focus = 1
		case "y", "Y":
			flash(0)
			return true
		case "n", "N":
			flash(1)
			return false
		case "enter", " ":
			flash(focus)
			return focus == 0
		case "esc", "eof":
			return false
		case "click":
			if mouseR == r && mouseC >= c+2 && mouseC <= c+4 {
				return false
			} else if mouseR < r || mouseR >= r+7 || mouseC < c || mouseC >= c+w {
				return false
			}
		}
	}
}

func pick(ttl string, items []string, sel int) int {
	top := 0
	n := len(items)
	if n == 0 {
		return -1
	}
	for {
		pumpall()
		draw()
		lw := runeLen(ttl) + 10
		for _, t := range items {
			lw = max(lw, runeLen(t)+6)
		}
		w := min(cols-4, lw+2)
		vh := min(n, rows-8)
		r := (rows - vh - 2) / 2
		c := (cols - w) / 2
		if sel < top {
			top = sel
		}
		if sel >= top+vh {
			top = sel - vh + 1
		}
		if top+vh > n {
			top = max(0, n-vh)
		}
		panel(r, c, vh+2, w, ttl)
		for i := 0; i < vh; i++ {
			st := style("black on_cyan")
			if top+i == sel {
				st = style("bold white on_green")
			}
			putText(r+1+i, c+1, runePad(" "+items[top+i], w-2), st)
		}
		hideCurs()
		flush()
		k, ok := inkey(100)
		if !ok || k == "release" || k == "drag" {
			continue
		}
		switch {
		case k == "eof":
			return -1
		case k == "enter":
			return sel
		case k == "esc":
			return -1
		case k == "up" || k == "wheelup":
			sel = max(0, sel-1)
		case k == "down" || k == "wheeldown":
			sel = min(n-1, sel+1)
		case k == "pgup":
			sel = max(0, sel-vh)
		case k == "pgdn":
			sel = min(n-1, sel+vh)
		case k == "home":
			sel = 0
		case k == "end":
			sel = n - 1
		case k == "click":
			if mouseR == r && mouseC >= c+2 && mouseC <= c+4 {
				return -1
			} else if mouseR > r && mouseR <= r+vh && mouseC > c && mouseC < c+w-1 {
				return top + mouseR - r - 1
			} else if mouseR < r || mouseR >= r+vh+2 || mouseC < c || mouseC >= c+w {
				return -1
			}
		case runeLen(k) == 1:
			for i, t := range items {
				if runeAt(t, 0) == k {
					sel = i
					break
				}
			}
		}
	}
}

func otherSessions() []sessEntry {
	var out []sessEntry
	for _, s := range sessList() {
		if ss != nil && s.name == ss.name {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func formatSessionRow(e sessEntry, checked bool) string {
	mk := "[ ]"
	if checked {
		mk = "[x]"
	}
	st := "Detached"
	if e.attached {
		st = "Attached"
	}
	return fmt.Sprintf("%s %s (%s)", mk, e.name, st)
}

func sessionsDialog(items []sessEntry) []string {
	n := len(items)
	if n == 0 {
		return nil
	}
	checked := make([]bool, n)
	sel, top, focus := 0, 0, 0
	bp := btnPress{armed: -1}
	var r, c, h, w, vh int
	var btns []dlgBtn
	collect := func() []string {
		res := []string{}
		for i, e := range items {
			if checked[i] {
				res = append(res, e.name)
			}
		}
		return res
	}
	render := func() {
		vh = min(5, min(n, max(1, rows-10)))
		h = vh + 5
		lw := 40
		for _, e := range items {
			lw = max(lw, runeLen(formatSessionRow(e, false))+6)
		}
		w = max(29, min(cols-4, min(56, lw)))
		r = max(1, (rows-h)/2)
		c = max(0, (cols-w)/2)
		if sel < top {
			top = sel
		}
		if sel >= top+vh {
			top = sel - vh + 1
		}
		if top+vh > n {
			top = max(0, n-vh)
		}
		panel(r, c, h, w, "Sessions")
		for i := 0; i < vh; i++ {
			idx := top + i
			st := style("black on_cyan")
			if idx == sel {
				if focus == 0 {
					st = style("bold white on_green")
				} else {
					st = style("bold white on_blue")
				}
			}
			row := runeSlice(formatSessionRow(items[idx], checked[idx]), 0, max(0, w-4))
			putText(r+1+i, c+1, runePad(" "+row, w-2), st)
		}
		if top > 0 {
			putText(r+1, c+w-2, "▲", style("bold yellow on_blue"))
		}
		if top+vh < n {
			putText(r+vh, c+w-2, "▼", style("bold yellow on_blue"))
		}
		cnc := c + w - 13
		okc := cnc - runeLen("  Close  ") - 3
		btns = []dlgBtn{
			{r: r + vh + 2, c: okc, lbl: "Close"},
			{r: r + vh + 2, c: cnc, lbl: "Cancel"},
		}
		bp.draw(btns, focus-1)
		hideCurs()
		flush()
	}
	flash := func(idx int) {
		bp.armed = idx
		bp.down = true
		render()
		time.Sleep(120 * time.Millisecond)
	}
	for {
		pumpall()
		draw()
		render()
		k, ok := inkey(100)
		if !ok {
			continue
		}
		if fired, used := bp.handleMouse(k, btns); used {
			if bp.armed >= 0 {
				focus = bp.armed + 1
			}
			if fired == 0 {
				flash(0)
				return collect()
			}
			if fired == 1 {
				flash(1)
				return nil
			}
			continue
		}
		if k == "release" || k == "drag" {
			continue
		}
		switch k {
		case "eof", "esc":
			return nil
		case "tab":
			focus = (focus + 1) % 3
		case "shift-tab":
			focus = (focus + 2) % 3
		case "left":
			if focus == 2 {
				focus = 1
			}
		case "right":
			if focus == 1 {
				focus = 2
			}
		case "enter":
			if focus == 2 {
				flash(1)
				return nil
			}
			flash(0)
			return collect()
		case " ":
			if focus == 1 {
				flash(0)
				return collect()
			}
			if focus == 2 {
				flash(1)
				return nil
			}
			checked[sel] = !checked[sel]
		case "up", "wheelup":
			if k == "wheelup" || focus == 0 {
				sel = max(0, sel-1)
			}
		case "down", "wheeldown":
			if k == "wheeldown" || focus == 0 {
				sel = min(n-1, sel+1)
			}
		case "pgup":
			if focus == 0 {
				sel = max(0, sel-vh)
			}
		case "pgdn":
			if focus == 0 {
				sel = min(n-1, sel+vh)
			}
		case "home":
			if focus == 0 {
				sel = 0
			}
		case "end":
			if focus == 0 {
				sel = n - 1
			}
		case "click":
			if mouseR == r && mouseC >= c+2 && mouseC <= c+4 {
				return nil
			} else if mouseR > r && mouseR <= r+vh && mouseC > c && mouseC < c+w-1 {
				focus = 0
				sel = top + mouseR - r - 1
				checked[sel] = !checked[sel]
			} else if mouseR < r || mouseR >= r+h || mouseC < c || mouseC >= c+w {
				return nil
			}
		}
	}
}

func note(ttl string, lines []string) {
	noteBox(ttl, lines, true)
}

func noteBox(ttl string, lines []string, closeHint bool) {
	top := 0
	n := len(lines)
	for {
		pumpall()
		draw()
		lw := runeLen(ttl) + 10
		for _, t := range lines {
			lw = max(lw, runeLen(t)+4)
		}
		w := min(cols-4, lw)
		hh := 1
		if !closeHint {
			hh = 0
		}
		vh := min(n, rows-6-hh)
		hint := ""
		if closeHint {
			hint = "Esc or any key closes"
		}
		if n > vh {
			if hint != "" {
				hint = "Up/Down scroll, " + hint
			} else {
				hint = "Up/Down scroll"
			}
			hh = 1
			vh = min(n, rows-7)
		}
		r := (rows - vh - 2 - hh) / 2
		c := (cols - w) / 2
		panel(r, c, vh+2+hh, w, ttl)
		for i := 0; i < vh; i++ {
			putText(r+1+i, c+1, runePad(lines[top+i], w-2), style("black on_c7"))
		}
		if hint != "" {
			putText(r+vh+1, c+2, runePad(hint, w-4), style("c8 on_c7"))
		}
		hideCurs()
		flush()
		k, ok := inkey(100)
		if !ok || k == "release" || k == "drag" {
			continue
		}
		switch k {
		case "up", "wheelup":
			top = max(0, top-1)
		case "down", "wheeldown":
			top = max(0, min(n-vh, top+1))
		case "pgup":
			top = max(0, top-vh)
		case "pgdn":
			top = max(0, min(n-vh, top+vh))
		default:
			return
		}
	}
}

func seltext(lines []string, y0, x0, y1, x1 int) string {
	var acc []string
	for y := y0; y <= y1; y++ {
		ln := ""
		if y >= 0 && y < len(lines) {
			ln = lines[y]
		}
		n := runeLen(ln)
		a := 0
		b := n
		if y == y0 {
			a = x0
		}
		if y == y1 {
			b = x1 + 1
		}
		acc = append(acc, runeSlice(ln, min(a, n), min(b, n)))
	}
	return strings.Join(acc, "\n")
}

func copymode(v *window) {
	lines := ptyText(v.id)
	i := ptyGetInfo(v.id)
	n := len(lines)
	if n == 0 {
		lines = []string{""}
		n = 1
	}
	vh := v.h - 2
	vw := v.w - 2
	cy := max(0, min(n-1, n-i.rows+i.cy))
	cx := max(0, min(vw-1, i.cx))
	top := max(0, n-vh)
	hasMk := false
	mkR, mkC := 0, 0
	for {
		if cy < top {
			top = cy
		}
		if cy >= top+vh {
			top = cy - vh + 1
		}
		draw()
		hideCurs()
		y0, x0, y1, x1 := cy, cx, cy, cx
		if hasMk {
			y0, x0 = mkR, mkC
			if cy < y0 || (cy == y0 && cx < x0) {
				y0, x0, y1, x1 = cy, cx, mkR, mkC
			}
		}
		for j := 0; j < vh; j++ {
			y := top + j
			raw := ""
			if y >= 0 && y < n {
				raw = lines[y]
			}
			ln := runePad(raw, vw)
			putText(v.r+1+j, v.c+1, ln, style("bold yellow on_blue"))
			if hasMk && y >= y0 && y <= y1 {
				a := 0
				if y == y0 {
					a = x0
				}
				b := vw
				if y == y1 {
					b = x1 + 1
				}
				putText(v.r+1+j, v.c+1+a, runeSlice(ln, a, b), style("blue on_c7"))
			}
		}
		curLn := runePad(lines[cy], vw)
		putText(v.r+1+cy-top, v.c+1+cx, runeSlice(curLn, cx, cx+1), style("black on_green"))
		putText(rows-1, 0, runePad(" COPY MODE  arrows move   Space marks, Space again copies   mouse drag copies   / search   Esc leaves", cols), style("black on_c7"))
		putText(rows-1, 1, "COPY MODE", style("red on_c7"))
		flush()
		k, ok := inkey(100)
		if !ok {
			continue
		}
		switch k {
		case "eof", "esc", "q":
			return
		case "up", "k":
			cy = max(0, cy-1)
		case "down", "j":
			cy = min(n-1, cy+1)
		case "left", "h":
			cx = max(0, cx-1)
		case "right", "l":
			cx = min(vw-1, cx+1)
		case "pgup", "ctrl-b":
			cy = max(0, cy-vh)
		case "pgdn", "ctrl-f":
			cy = min(n-1, cy+vh)
		case "home", "0":
			cx = 0
		case "end", "$":
			cx = max(0, runeLen(lines[cy])-1)
		case "g":
			cy = 0
		case "G":
			cy = n - 1
		case "wheelup":
			cy = max(0, cy-3)
		case "wheeldown":
			cy = min(n-1, cy+3)
		case "/", "n":
			if k == "/" {
				if s, ok := ask("Search", "Find text going down:", SS); ok {
					SS = s
				}
			}
			if SS != "" {
				for j := 0; j < n; j++ {
					y := (cy + 1 + j) % n
					if at := runeIdx(lines[y], SS); at >= 0 {
						cy = y
						cx = at
						break
					}
				}
			}
		case " ", "enter":
			if !hasMk {
				hasMk = true
				mkR, mkC = cy, cx
			} else {
				PB = seltext(lines, y0, x0, y1, x1)
				say(fmt.Sprintf("Copied %d characters (paste with F8)", runeLen(PB)))
				return
			}
		case "click", "drag", "release":
			ry := mouseR - v.r - 1
			if ry >= 0 && ry < vh {
				cy = min(n-1, top+ry)
				cx = max(0, min(vw-1, mouseC-v.c-1))
				if k == "click" {
					hasMk = true
					mkR, mkC = cy, cx
				} else if k == "release" && hasMk {
					if mkR != cy || mkC != cx {
						PB = seltext(lines, y0, x0, y1, x1)
						say(fmt.Sprintf("Copied %d characters (paste with F8)", runeLen(PB)))
						return
					}
					hasMk = false
				}
			} else if k == "click" {
				return
			}
		}
	}
}

func kmove() {
	v := W[len(W)-1]
	KMV = v.n
	for {
		hh := rows - 3
		MSG = "MOVE/SIZE: arrows move, Shift+arrows or HJKL resize, Enter done"
		MT = nowMS() + 1000
		pumpall()
		draw()
		flush()
		k, ok := inkey(100)
		if !ok {
			continue
		}
		if k == "eof" {
			break
		}
		switch k {
		case "up", "k":
			v.r = max(1, v.r-1)
			v.zm = false
		case "down", "j":
			v.r = min(1+hh-v.h, v.r+1)
			v.zm = false
		case "left", "h":
			v.c = max(0, v.c-1)
			v.zm = false
		case "right", "l":
			v.c = min(cols-v.w, v.c+1)
			v.zm = false
		case "shift-up", "alt-up", "K", "-":
			v.h = max(5, v.h-1)
			v.zm = false
			fitpty(v)
		case "shift-down", "alt-down", "J", "+", "=":
			v.h = min(1+hh-v.r, v.h+1)
			v.zm = false
			fitpty(v)
		case "shift-left", "alt-left", "H", "<":
			v.w = max(16, v.w-1)
			v.zm = false
			fitpty(v)
		case "shift-right", "alt-right", "L", ">":
			v.w = min(cols-v.c, v.w+1)
			v.zm = false
			fitpty(v)
		case "enter", "esc", "q", " ":
			goto done
		}
	}
done:
	KMV = -1
	MSG = ""
	fitpty(v)
}

func hit(r, c int) *window {
	for i := len(W) - 1; i >= 0; i-- {
		x := W[i]
		if r >= x.r && r < x.r+x.h && c >= x.c && c < x.c+x.w {
			return x
		}
	}
	return nil
}

func mouse(k string) {
	PFX = false
	r, c := mouseR, mouseC
	hh := rows - 3
	if k == "release" {
		if DRG != nil {
			fitpty(DRG.v)
			DRG = nil
		}
		return
	}
	if k == "drag" {
		if DRG != nil {
			v := DRG.v
			if DRG.mode == "move" {
				v.r = max(1, min(r-DRG.dr, 1+hh-v.h))
				v.c = max(0, min(c-DRG.dc, cols-v.w))
			} else {
				if DRG.ew {
					v.w = max(16, min(c+DRG.dc-v.c+1, cols-v.c))
				}
				if DRG.el {
					rt := v.c + v.w
					nc := max(0, min(c-DRG.dl, rt-16))
					v.w = rt - nc
					v.c = nc
				}
				if DRG.eh {
					v.h = max(5, min(r-v.r+1, 1+hh-v.r))
				}
				if nowMS()-v.rt > 60 {
					fitpty(v)
				}
			}
		}
		return
	}
	if k == "wheelup" || k == "wheeldown" {
		if v := hit(r, c); v != nil {
			i := ptyGetInfo(v.id)
			if i.alt {
				dir := "down"
				if k == "wheelup" {
					dir = "up"
				}
				for t := 0; t < 3; t++ {
					ptyKey(v.id, dir)
				}
			} else if k == "wheelup" {
				v.off = min(i.sb, v.off+3)
			} else {
				v.off = max(0, v.off-3)
			}
		}
		return
	}
	if r == 0 {
		if i := menuat(c); i >= 0 {
			if a := domenu(i); a != "" {
				act(a)
			}
		}
		return
	}
	if r == rows-1 {
		for _, s := range SB {
			if c >= s.x0 && c < s.x1 {
				act(s.act)
				break
			}
		}
		return
	}
	if r == rows-2 {
		for _, t := range TB {
			if c >= t.x0 && c < t.x1 {
				selnum(t.num)
				break
			}
		}
		return
	}
	v := hit(r, c)
	if v == nil {
		return
	}
	wasHot := len(W) > 0 && W[len(W)-1].n == v.n
	focus(v)
	if r == v.r {
		if wasHot && v.w >= 12 && c >= v.c+2 && c <= v.c+4 {
			if yn(fmt.Sprintf("Close window %d (%s)?", v.n, wtitle(v))) {
				closewin(v, "closed")
			}
		} else if wasHot && v.w >= 12 && c >= v.c+v.w-5 && c <= v.c+v.w-3 {
			zoomx(v)
		} else if !v.zm {
			DRG = &dragState{v: v, mode: "move", dr: r - v.r, dc: c - v.c}
		}
	} else if r == v.r+v.h-1 || c == v.c+v.w-1 || c == v.c {
		ew := c == v.c+v.w-1 || (r == v.r+v.h-1 && c >= v.c+v.w-2)
		el := c == v.c || (r == v.r+v.h-1 && c <= v.c+1)
		eh := r == v.r+v.h-1
		dc := 0
		if ew {
			dc = v.c + v.w - 1 - c
		}
		dl := 0
		if el {
			dl = c - v.c
		}
		v.zm = false
		DRG = &dragState{v: v, mode: "size", dc: dc, dl: dl, ew: ew, el: el, eh: eh}
	}
}

func runcmd(s string) {
	f := strings.Fields(s)
	if len(f) == 0 {
		return
	}
	c := f[0]
	rest := strings.Join(f[1:], " ")
	switch {
	case c == "screen":
		newwin(rest)
	case c == "title":
		W[len(W)-1].ti = rest
	case c == "select" && rest != "":
		if n, err := strconv.Atoi(rest); err == nil {
			selnum(n)
		} else {
			say("No window " + rest)
		}
	case c == "hardcopy" && rest != "":
		hcopy(rest)
	case cmMap[c] != "":
		act(cmMap[c])
	default:
		say(fmt.Sprintf("Unknown command %s. Try: screen, title, select, detach, quit, tile, help", c))
	}
}

func hcopy(p string) {
	data := strings.Join(ptyText(W[len(W)-1].id), "\n")
	if err := os.WriteFile(p, []byte(data), 0o644); err == nil {
		say("Wrote " + p)
	} else {
		say(fmt.Sprintf("Cannot write %s: %v", p, err))
	}
}

func act(a string) {
	switch a {
	case "new":
		newwin("")
	case "newcmd":
		if s, ok := ask("New window", "Command to run (empty = your shell):", ""); ok {
			newwin(s)
		}
	case "rename":
		v := W[len(W)-1]
		if s, ok := ask("Rename window", fmt.Sprintf("Title for window %d:", v.n), wtitle(v)); ok {
			v.ti = s
		}
	case "kill":
		v := W[len(W)-1]
		if yn(fmt.Sprintf("Kill window %d (%s)?", v.n, wtitle(v))) {
			closewin(v, "killed")
		}
	case "detach":
		if os.Getenv("SCREENY_DAEMON") != "" {
			sessDetach()
		} else {
			say("Not a session (started with -n), nothing to detach from")
		}
	case "quit":
		if yn("Quit the session and close every window?") {
			for _, v := range W {
				ptyKill(v.id)
			}
			panic(exitErr(0))
		}
	case "next":
		cyc(1)
	case "prev":
		cyc(-1)
	case "other":
		if v := findWin(LAST); v != nil {
			focus(v)
		} else {
			cyc(1)
		}
	case "list":
		ws := sortedWins()
		items := make([]string, len(ws))
		at := 0
		topN := W[len(W)-1].n
		for i, x := range ws {
			mk := " "
			if x.fl {
				mk = "!"
			}
			items[i] = fmt.Sprintf("%d%s %s", x.n, mk, wtitle(x))
			if x.n == topN {
				at = i
			}
		}
		if j := pick("Windows", items, at); j >= 0 {
			focus(ws[j])
		}
	case "sessions":
		others := otherSessions()
		if len(others) == 0 {
			say("No other sessions")
			return
		}
		names := sessionsDialog(others)
		if names == nil {
			return
		}
		if len(names) == 0 {
			say("No sessions selected")
			return
		}
		closed, failed := 0, 0
		for _, name := range names {
			if err := sessQuit(name); err != nil {
				failed++
			} else {
				closed++
			}
		}
		if failed > 0 {
			say(fmt.Sprintf("Closed %d, failed %d session(s)", closed, failed))
		} else if closed == 1 {
			say("Closed 1 session")
		} else {
			say(fmt.Sprintf("Closed %d sessions", closed))
		}
	case "tile":
		tile(0)
	case "tileh":
		tile(1)
	case "tilev":
		tile(2)
	case "cascade":
		cascade()
	case "zoom":
		zoomx(W[len(W)-1])
	case "move":
		kmove()
	case "copy":
		W[len(W)-1].off = 0
		copymode(W[len(W)-1])
	case "paste":
		if PB == "" {
			say("Paste buffer is empty: copy first (F7)")
		} else {
			ptyPut(W[len(W)-1].id, PB)
		}
	case "hardcopy":
		v := W[len(W)-1]
		if s, ok := ask("Save screen", "Write window text (with history) to file:", fmt.Sprintf("hardcopy.%d", v.n)); ok && s != "" {
			hcopy(s)
		}
	case "clear":
		ptyKey(W[len(W)-1].id, "ctrl-l")
	case "sendctl":
		ptyKey(W[len(W)-1].id, "ctrl-a")
	case "redraw":
		tty(false)
		tty(true)
	case "monitor":
		MON = !MON
		onoff := "off"
		if MON {
			onoff = "on"
		}
		say("Background output monitor is " + onoff)
	case "cmd":
		if s, ok := ask("Command", "screen, title, select N, detach, tile, hardcopy FILE ...:", ""); ok {
			runcmd(s)
		}
	case "info":
		v := W[len(W)-1]
		i := ptyGetInfo(v.id)
		note(fmt.Sprintf("Window %d", v.n), []string{
			fmt.Sprintf("  Title:       %s", wtitle(v)),
			fmt.Sprintf("  Size:        %d x %d", i.cols, i.rows),
			fmt.Sprintf("  History:     %d lines", i.sb),
			fmt.Sprintf("  Windows:     %d", len(W)),
			fmt.Sprintf("  Session:     %s", NM),
		})
	case "help":
		note("Help", helpLines)
	case "about":
		noteBox("About", []string{
			fmt.Sprintf("  screeny %s (build %d), by David Levinson", ver, buildNum),
			"  A screen(1) with windows, menus and a mouse.",
			"",
			"  Terminal emulation: built-in (xterm-256color).",
			"  Sessions survive detach: screeny -r to come back.",
		}, false)
	case "menu":
		if m := domenu(0); m != "" {
			act(m)
		}
	}
}

func sendkey(k string) {
	v := W[len(W)-1]
	v.off = 0
	if ptyKey(v.id, k) {
		time.Sleep(4 * time.Millisecond)
	}
}

func prefix(k string) {
	PFX = false
	if a, ok := pkMap[k]; ok {
		act(a)
	} else if len(k) == 1 && k[0] >= '0' && k[0] <= '9' {
		selnum(int(k[0] - '0'))
	} else if len(W) > 0 {
		ptyKey(W[len(W)-1].id, k)
	}
}

func runEventLoop(cmd string) {
	tty(true)
	setDrag(true)
	newwin(cmd)
	for {
		n := pumpall()
		if n > 0 || nowMS()-LT >= 1000 {
			DIRTY = true
		}
		if MSG != "" && nowMS() > MT {
			MSG = ""
			DIRTY = true
		}
		var k string
		var ok bool
		if sessOff() {
			k, ok = inkey(250)
		} else {
			if DIRTY {
				draw()
				flush()
				LT = nowMS()
				DIRTY = false
			}
			k, ok = inkey(20)
		}
		if !ok {
			continue
		}
		DIRTY = true
		switch {
		case k == "resize":
			relayout()
		case k == "eof":
			panic(exitErr(0))
		case k == "click" || k == "rclick" || k == "drag" || k == "release" || k == "wheelup" || k == "wheeldown":
			mouse(k)
		case PFX:
			prefix(k)
		case k == "ctrl-a":
			PFX = true
		case fkMap[k] != "":
			act(fkMap[k])
		default:
			sendkey(k)
		}
	}
}
