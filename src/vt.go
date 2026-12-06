package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const sbMax = 2000 // scrollback lines kept per terminal

type vcell struct {
	r      rune
	fg, bg int16 // -1 default, else 0..255
	a      uint8 // 1 bold 2 dim 4 italic 8 underline 16 reverse
}

type vt struct {
	rows, cols               int
	g, hold                  [][]vcell
	sb                       [][]vcell
	cx, cy, top, bot         int
	pen                      vcell
	pend, awrap, origin, ins bool
	appc, curv, alt          bool
	sx, sy                   int
	spen                     vcell
	sorg                     bool
	tabs                     []bool
	st                       int // 0 ground 1 esc 2 csi 3 osc 4 string 5 charset 6 esc inside string
	strk, inter              byte
	buf, u                   []byte
	title                    string
	reply                    func(string)
	cs                       [2]bool // line drawing set in G0 / G1
	gl                       int
	bell                     bool
	last                     rune
}

var dflt = vcell{' ', -1, -1, 0}

func newVT(rows, cols int, reply func(string)) *vt {
	v := &vt{curv: true, awrap: true, pen: dflt, reply: reply}
	v.resize(rows, cols)
	return v
}

func (v *vt) emptyRow() []vcell {
	r := make([]vcell, v.cols)
	for i := range r {
		r[i] = dflt
	}
	return r
}

func (v *vt) fit(g [][]vcell) [][]vcell {
	for len(g) < v.rows {
		g = append(g, v.emptyRow())
	}
	for i, r := range g {
		if len(r) != v.cols {
			n := v.emptyRow()
			copy(n, r)
			g[i] = n
		}
	}
	return g
}

func (v *vt) resize(rows, cols int) {
	rows, cols = max(rows, 1), max(cols, 1)
	if v.g != nil {
		main := &v.g
		if v.alt {
			main = &v.hold
		}
		for len(*main) > rows {
			if !v.alt && v.cy > 0 {
				v.sb = append(v.sb, (*main)[0])
				*main = (*main)[1:]
				v.cy--
			} else {
				*main = (*main)[:len(*main)-1]
			}
		}
		if v.alt {
			v.g = v.g[:min(len(v.g), rows)]
		}
	}
	v.rows, v.cols = rows, cols
	v.g = v.fit(v.g)
	if v.hold != nil {
		v.hold = v.fit(v.hold)
	}
	v.tabs = make([]bool, cols)
	for i := 0; i < cols; i += 8 {
		v.tabs[i] = true
	}
	v.top, v.bot = 0, rows-1
	v.cx, v.cy = min(v.cx, cols-1), min(v.cy, rows-1)
	v.pend = false
}

func (v *vt) reset() {
	v.pen, v.pend, v.awrap, v.origin, v.ins, v.appc, v.curv = dflt, false, true, false, false, false, true
	v.cs, v.gl, v.cx, v.cy = [2]bool{}, 0, 0, 0
	if v.alt {
		v.alt, v.hold = false, nil
	}
	v.g = nil
	v.resize(v.rows, v.cols)
}

func (v *vt) blank() vcell { return vcell{' ', -1, v.pen.bg, 0} }

func (v *vt) clear(row, c0, c1 int) {
	for x := max(c0, 0); x < min(c1, v.cols); x++ {
		v.g[row][x] = v.blank()
	}
}

func (v *vt) newRow() []vcell {
	r := make([]vcell, v.cols)
	b := v.blank()
	for i := range r {
		r[i] = b
	}
	return r
}

func (v *vt) scroll(n int) {
	for ; n > 0; n-- {
		if v.top == 0 && !v.alt {
			v.sb = append(v.sb, v.g[0])
			if len(v.sb) > sbMax+200 {
				v.sb = append([][]vcell(nil), v.sb[len(v.sb)-sbMax:]...)
			}
		}
		copy(v.g[v.top:v.bot], v.g[v.top+1:v.bot+1])
		v.g[v.bot] = v.newRow()
	}
}

func (v *vt) rscroll(n int) {
	for ; n > 0; n-- {
		copy(v.g[v.top+1:v.bot+1], v.g[v.top:v.bot])
		v.g[v.top] = v.newRow()
	}
}

func (v *vt) lf() {
	if v.cy == v.bot {
		v.scroll(1)
	} else if v.cy < v.rows-1 {
		v.cy++
	}
}

var lineDraw = []rune("◆▒␉␌␍␊°±␤␋┘┐┌└┼⎺⎻─⎼⎽├┤┴┬│≤≥π≠£·")

func (v *vt) put(r rune) {
	if v.cs[v.gl] && r >= '`' && r <= '~' {
		r = lineDraw[r-'`']
	}
	if v.pend {
		v.cx, v.pend = 0, false
		v.lf()
	}
	if v.ins {
		copy(v.g[v.cy][v.cx+1:], v.g[v.cy][v.cx:])
	}
	v.g[v.cy][v.cx] = vcell{r, v.pen.fg, v.pen.bg, v.pen.a}
	v.last = r
	if v.cx < v.cols-1 {
		v.cx++
	} else if v.awrap {
		v.pend = true
	}
}

func (v *vt) feed(b []byte) {
	for _, c := range b {
		switch v.st {
		case 0:
			v.ground(c)
		case 1:
			v.esc(c)
		case 2:
			switch {
			case c >= 0x40 && c <= 0x7e:
				v.csi(c)
				v.st = 0
			case c == 0x18 || c == 0x1a:
				v.st = 0
			case c == 0x1b:
				v.st = 1
			case len(v.buf) < 64:
				v.buf = append(v.buf, c)
			}
		case 3, 4:
			switch {
			case c == 7 && v.st == 3:
				v.osc()
				v.st = 0
			case c == 0x1b:
				v.st = 6
			case v.st == 3 && len(v.buf) < 512:
				v.buf = append(v.buf, c)
			}
		case 5:
			if v.inter == '(' {
				v.cs[0] = c == '0'
			} else if v.inter == ')' {
				v.cs[1] = c == '0'
			}
			v.st = 0
		case 6:
			if c == '\\' {
				if v.strk == ']' {
					v.osc()
				}
				v.st = 0
			} else {
				v.esc(c)
			}
		}
	}
}

func (v *vt) ground(c byte) {
	switch {
	case c == 0x1b:
		v.st = 1
	case c == 7:
		v.bell = true
	case c == 8:
		v.cx, v.pend = max(v.cx-1, 0), false
	case c == 9:
		v.cx, v.pend = v.nextTab(v.cx), false
	case c == 10 || c == 11 || c == 12:
		v.lf()
		v.pend = false
	case c == 13:
		v.cx, v.pend = 0, false
	case c == 14 || c == 15:
		v.gl = 15 - int(c)
	case c < 0x20 || c == 0x7f:
	case c < 0x80:
		v.put(rune(c))
	default:
		v.u = append(v.u, c)
		if utf8.FullRune(v.u) {
			r, _ := utf8.DecodeRune(v.u)
			v.u = v.u[:0]
			v.put(r)
		} else if len(v.u) >= 4 {
			v.u = v.u[:0]
		}
	}
}

func (v *vt) nextTab(x int) int {
	for x++; x < v.cols-1; x++ {
		if v.tabs[x] {
			return x
		}
	}
	return v.cols - 1
}

func (v *vt) save() { v.sx, v.sy, v.spen, v.sorg = v.cx, v.cy, v.pen, v.origin }
func (v *vt) restore() {
	v.cx, v.cy, v.pen, v.origin, v.pend = min(v.sx, v.cols-1), min(v.sy, v.rows-1), v.spen, v.sorg, false
}

func (v *vt) esc(c byte) {
	v.st = 0
	switch c {
	case '[':
		v.st, v.buf = 2, v.buf[:0]
	case ']':
		v.st, v.strk, v.buf = 3, ']', v.buf[:0]
	case 'P', '_', '^', 'X':
		v.st, v.strk = 4, c
	case '(', ')', '*', '+', '#', ' ', '%':
		v.st, v.inter = 5, c
	case '7':
		v.save()
	case '8':
		v.restore()
	case 'D':
		v.lf()
	case 'E':
		v.cx = 0
		v.lf()
	case 'M':
		if v.cy == v.top {
			v.rscroll(1)
		} else if v.cy > 0 {
			v.cy--
		}
	case 'H':
		v.tabs[v.cx] = true
	case 'c':
		v.reset()
	case 0x1b:
		v.st = 1
	}
}

func (v *vt) osc() {
	if i := strings.IndexByte(string(v.buf), ';'); i > 0 {
		if k := string(v.buf[:i]); k == "0" || k == "2" {
			v.title = string(v.buf[i+1:])
		}
	}
}

func (v *vt) goTo(row, col int) {
	lo, hi := 0, v.rows-1
	if v.origin {
		row += v.top
		lo, hi = v.top, v.bot
	}
	v.cy, v.cx, v.pend = min(max(row, lo), hi), min(max(col, 0), v.cols-1), false
}

func (v *vt) up(n int) {
	lo := 0
	if v.cy >= v.top {
		lo = v.top
	}
	v.cy, v.pend = max(lo, v.cy-n), false
}

func (v *vt) down(n int) {
	hi := v.rows - 1
	if v.cy <= v.bot {
		hi = v.bot
	}
	v.cy, v.pend = min(hi, v.cy+n), false
}

func (v *vt) csi(fin byte) {
	p, priv := string(v.buf), byte(0)
	if p != "" && strings.IndexByte("?<=>", p[0]) >= 0 {
		priv, p = p[0], p[1:]
	}
	if strings.ContainsAny(p, " !\"$'") {
		return
	}
	var ps []int
	if p != "" {
		for _, f := range strings.Split(strings.ReplaceAll(p, ":", ";"), ";") {
			x, _ := strconv.Atoi(f)
			ps = append(ps, x)
		}
	}
	n := func(i, d int) int {
		if i < len(ps) && ps[i] > 0 {
			return ps[i]
		}
		return d
	}
	switch fin {
	case 'A':
		v.up(n(0, 1))
	case 'B', 'e':
		v.down(n(0, 1))
	case 'C', 'a':
		v.cx, v.pend = min(v.cols-1, v.cx+n(0, 1)), false
	case 'D':
		v.cx, v.pend = max(0, v.cx-n(0, 1)), false
	case 'E':
		v.down(n(0, 1))
		v.cx = 0
	case 'F':
		v.up(n(0, 1))
		v.cx = 0
	case 'G', '`':
		v.cx, v.pend = min(max(n(0, 1)-1, 0), v.cols-1), false
	case 'H', 'f':
		v.goTo(n(0, 1)-1, n(1, 1)-1)
	case 'd':
		v.goTo(n(0, 1)-1, v.cx)
	case 'I':
		for i := n(0, 1); i > 0; i-- {
			v.cx = v.nextTab(v.cx)
		}
	case 'Z':
		for i := n(0, 1); i > 0; i-- {
			for v.cx--; v.cx > 0 && !v.tabs[v.cx]; v.cx-- {
			}
			v.cx = max(v.cx, 0)
		}
	case 'J':
		switch n(0, 0) {
		case 0:
			v.clear(v.cy, v.cx, v.cols)
			for y := v.cy + 1; y < v.rows; y++ {
				v.clear(y, 0, v.cols)
			}
		case 1:
			v.clear(v.cy, 0, v.cx+1)
			for y := 0; y < v.cy; y++ {
				v.clear(y, 0, v.cols)
			}
		case 2:
			for y := 0; y < v.rows; y++ {
				v.clear(y, 0, v.cols)
			}
		case 3:
			v.sb = nil
		}
	case 'K':
		switch n(0, 0) {
		case 0:
			v.clear(v.cy, v.cx, v.cols)
		case 1:
			v.clear(v.cy, 0, v.cx+1)
		case 2:
			v.clear(v.cy, 0, v.cols)
		}
	case 'L', 'M':
		if v.cy >= v.top && v.cy <= v.bot {
			t := v.top
			v.top = v.cy
			if fin == 'L' {
				v.rscroll(min(n(0, 1), v.bot-v.cy+1))
			} else {
				ts := v.alt
				v.alt = true
				v.scroll(min(n(0, 1), v.bot-v.cy+1))
				v.alt = ts
			}
			v.top, v.cx = t, 0
		}
	case '@':
		k := min(n(0, 1), v.cols-v.cx)
		row := v.g[v.cy]
		copy(row[v.cx+k:], row[v.cx:])
		v.clear(v.cy, v.cx, v.cx+k)
	case 'P':
		k := min(n(0, 1), v.cols-v.cx)
		row := v.g[v.cy]
		copy(row[v.cx:], row[v.cx+k:])
		v.clear(v.cy, v.cols-k, v.cols)
	case 'X':
		v.clear(v.cy, v.cx, v.cx+n(0, 1))
	case 'S':
		ts := v.alt
		v.alt = true
		v.scroll(n(0, 1))
		v.alt = ts
	case 'T':
		v.rscroll(n(0, 1))
	case 'b':
		for i := n(0, 1); i > 0 && v.last != 0; i-- {
			v.put(v.last)
		}
	case 'm':
		v.sgr(ps)
	case 'r':
		t, b := n(0, 1)-1, n(1, v.rows)-1
		if t < b && b < v.rows {
			v.top, v.bot = t, b
		}
		v.goTo(0, 0)
	case 's':
		if priv == 0 {
			v.save()
		}
	case 'u':
		v.restore()
	case 'h', 'l':
		for _, x := range ps {
			switch {
			case priv == '?' && x == 1:
				v.appc = fin == 'h'
			case priv == '?' && x == 6:
				v.origin = fin == 'h'
				v.goTo(0, 0)
			case priv == '?' && x == 7:
				v.awrap, v.pend = fin == 'h', false
			case priv == '?' && x == 25:
				v.curv = fin == 'h'
			case priv == '?' && (x == 47 || x == 1047 || x == 1049):
				v.swap(fin == 'h', x == 1049)
			case priv == 0 && x == 4:
				v.ins = fin == 'h'
			}
		}
	case 'g':
		if n(0, 0) == 3 {
			v.tabs = make([]bool, v.cols)
		} else {
			v.tabs[v.cx] = false
		}
	case 'n':
		if v.reply != nil && priv == 0 {
			if n(0, 0) == 5 {
				v.reply("\x1b[0n")
			} else if n(0, 0) == 6 {
				row := v.cy
				if v.origin {
					row -= v.top
				}
				v.reply(fmt.Sprintf("\x1b[%d;%dR", row+1, v.cx+1))
			}
		}
	case 'c':
		if v.reply != nil {
			if priv == '>' {
				v.reply("\x1b[>0;0;0c")
			} else if priv == 0 {
				v.reply("\x1b[?1;2c")
			}
		}
	}
}

func (v *vt) swap(on, save bool) {
	if on == v.alt {
		return
	}
	if on {
		if save {
			v.save()
		}
		v.hold, v.alt = v.g, true
		v.g = nil
		v.g = v.fit(v.g)
	} else {
		v.g, v.hold, v.alt = v.hold, nil, false
		if save {
			v.restore()
		}
	}
	v.top, v.bot, v.pend = 0, v.rows-1, false
}

func rgb256(r, g, b int) int16 {
	q := func(x int) int { return min(max((x*5+127)/255, 0), 5) }
	return int16(16 + 36*q(r) + 6*q(g) + q(b))
}

func (v *vt) sgr(ps []int) {
	if len(ps) == 0 {
		ps = []int{0}
	}
	bit := func(on bool, m uint8) {
		if on {
			v.pen.a |= m
		} else {
			v.pen.a &^= m
		}
	}
	for i := 0; i < len(ps); i++ {
		x := ps[i]
		switch {
		case x == 0:
			v.pen = dflt
		case x == 1 || x == 2 || x == 3 || x == 4 || x == 7:
			bit(true, map[int]uint8{1: 1, 2: 2, 3: 4, 4: 8, 7: 16}[x])
		case x == 22:
			v.pen.a &^= 3
		case x == 23 || x == 24 || x == 27:
			bit(false, map[int]uint8{23: 4, 24: 8, 27: 16}[x])
		case x >= 30 && x <= 37:
			v.pen.fg = int16(x - 30)
		case x == 39:
			v.pen.fg = -1
		case x >= 40 && x <= 47:
			v.pen.bg = int16(x - 40)
		case x == 49:
			v.pen.bg = -1
		case x >= 90 && x <= 97:
			v.pen.fg = int16(x - 82)
		case x >= 100 && x <= 107:
			v.pen.bg = int16(x - 92)
		case x == 38 || x == 48:
			c := int16(-1)
			if i+2 < len(ps) && ps[i+1] == 5 {
				c, i = int16(ps[i+2]&255), i+2
			} else if i+4 < len(ps) && ps[i+1] == 2 {
				c, i = rgb256(ps[i+2], ps[i+3], ps[i+4]), i+4
			}
			if x == 38 {
				v.pen.fg = c
			} else {
				v.pen.bg = c
			}
		}
	}
}

var (
	vsCache = map[int]uint32{}
	cnames  = []string{"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"}
)

func cellStyle(c vcell) uint32 {
	k := int(c.fg+1) | int(c.bg+1)<<9 | int(c.a)<<18
	if id, ok := vsCache[k]; ok {
		return id
	}
	var w []string
	for i, n := range []string{"bold", "dim", "italic", "ul", "rev"} {
		if c.a&(1<<i) != 0 {
			w = append(w, n)
		}
	}
	nm := func(x int16) string {
		if x < 8 {
			return cnames[x]
		}
		return "c" + strconv.Itoa(int(x))
	}
	if c.fg >= 0 {
		w = append(w, nm(c.fg))
	}
	if c.bg >= 0 {
		w = append(w, "on_"+nm(c.bg))
	}
	vsCache[k] = style(strings.Join(w, " "))
	return vsCache[k]
}

func (v *vt) line(i int) []vcell {
	if i < 0 {
		return nil
	}
	if i < len(v.sb) {
		return v.sb[i]
	}
	if i -= len(v.sb); i < len(v.g) {
		return v.g[i]
	}
	return nil
}

func (v *vt) text() []string {
	var ls []string
	for i := 0; v.line(i) != nil; i++ {
		var b strings.Builder
		for _, c := range v.line(i) {
			b.WriteRune(c.r)
		}
		ls = append(ls, strings.TrimRight(b.String(), " "))
	}
	return ls
}
