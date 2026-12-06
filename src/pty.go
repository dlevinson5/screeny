package main

import (
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

type ptyS struct {
	f    *os.File
	cmd  *exec.Cmd
	v    *vt
	mu   sync.Mutex
	buf  []byte
	dead bool
}

type ptyInfo struct {
	title string
	cx    int
	cy    int
	rows  int
	cols  int
	curs  bool
	alt   bool
	sb    int
	bell  bool
}

var (
	ptys    = map[int]*ptyS{}
	ptyNext = 1
)

func ioctl(f *os.File, req uintptr, p any) error {
	var err error
	rc, e := f.SyscallConn()
	if e != nil {
		return e
	}
	rc.Control(func(fd uintptr) {
		var a uintptr
		switch x := p.(type) {
		case *uint32:
			a = uintptr(unsafe.Pointer(x))
		case *[128]byte:
			a = uintptr(unsafe.Pointer(x))
		case *[4]uint16:
			a = uintptr(unsafe.Pointer(x))
		}
		if _, _, en := syscall.Syscall(syscall.SYS_IOCTL, fd, req, a); en != 0 {
			err = en
		}
	})
	return err
}

func (p *ptyS) size(rows, cols int) {
	ws := [4]uint16{uint16(rows), uint16(cols), 0, 0}
	ioctl(p.f, syscall.TIOCSWINSZ, &ws)
	p.v.resize(rows, cols)
}

func ptyOpen(rows, cols int, cmd string) (int, error) {
	m, s, err := openPty()
	if err != nil {
		return 0, err
	}
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/sh"
	}
	c := exec.Command(sh)
	if cmd != "" {
		c = exec.Command("/bin/sh", "-c", cmd)
	}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "SCREENY_DAEMON=") && !strings.HasPrefix(e, "TOK_DAEMON=") && !strings.HasPrefix(e, "TERM=") {
			c.Env = append(c.Env, e)
		}
	}
	c.Env = append(c.Env, "TERM=xterm-256color")
	c.Stdin, c.Stdout, c.Stderr = s, s, s
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	p := &ptyS{f: m, cmd: c}
	p.v = newVT(rows, cols, func(r string) { m.WriteString(r) })
	p.size(rows, cols)
	if err := c.Start(); err != nil {
		m.Close()
		s.Close()
		return 0, err
	}
	s.Close()
	go c.Wait()
	go func() {
		b := make([]byte, 32768)
		for {
			n, err := m.Read(b)
			p.mu.Lock()
			p.buf = append(p.buf, b[:n]...)
			if err != nil {
				p.dead = true
			}
			p.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	id := ptyNext
	ptyNext++
	ptys[id] = p
	return id, nil
}

func ptyPump(id int) (int, bool) {
	p := ptys[id]
	if p == nil {
		return 0, false
	}
	p.mu.Lock()
	b, dead := p.buf, p.dead
	p.buf = nil
	p.mu.Unlock()
	p.v.feed(b)
	if dead && len(b) == 0 {
		return 0, false
	}
	return len(b), true
}

func ptyPut(id int, text string) error {
	p := ptys[id]
	if p == nil {
		return nil
	}
	_, err := p.f.WriteString(text)
	return err
}

var keyBytes = map[string]string{
	"enter": "\r", "tab": "\t", "shift-tab": "\x1b[Z", "bs": "\x7f", "esc": "\x1b",
	"del": "\x1b[3~", "ins": "\x1b[2~", "pgup": "\x1b[5~", "pgdn": "\x1b[6~",
	"ctrl-space": "\x00", "alt-enter": "\x1b\r", "alt-bs": "\x1b\x7f", "alt-tab": "\x1b\t",
	"f1": "\x1bOP", "f2": "\x1bOQ", "f3": "\x1bOR", "f4": "\x1bOS",
	"f5": "\x1b[15~", "f6": "\x1b[17~", "f7": "\x1b[18~", "f8": "\x1b[19~",
	"f9": "\x1b[20~", "f10": "\x1b[21~", "f11": "\x1b[23~", "f12": "\x1b[24~",
}

func keyToBytes(k string, appc bool) string {
	if s, ok := keyBytes[k]; ok {
		return s
	}
	mod := ""
	for _, m := range [][2]string{{"shift-", "2"}, {"alt-", "3"}, {"ctrl-", "5"}} {
		if strings.HasPrefix(k, m[0]) && len(k) > len(m[0]) {
			mod, k = m[1], k[len(m[0]):]
			break
		}
	}
	if d, ok := map[string]string{"up": "A", "down": "B", "right": "C", "left": "D", "home": "H", "end": "F"}[k]; ok {
		switch {
		case mod != "":
			return "\x1b[1;" + mod + d
		case appc:
			return "\x1bO" + d
		}
		return "\x1b[" + d
	}
	if mod == "" && len([]rune(k)) == 1 {
		return k
	}
	if mod == "3" && len([]rune(k)) == 1 {
		return "\x1b" + k
	}
	if mod == "5" && len(k) == 1 && k[0] >= 'a' && k[0] <= 'z' {
		return string(rune(k[0] - 'a' + 1))
	}
	return ""
}

func ptyKey(id int, k string) bool {
	p := ptys[id]
	if p == nil {
		return false
	}
	s := keyToBytes(k, p.v.appc)
	if s == "" {
		return false
	}
	_, err := p.f.WriteString(s)
	return err == nil
}

func ptySize(id, r, c int) {
	if p := ptys[id]; p != nil {
		p.size(r, c)
	}
}

func ptyShow(id, r0, c0, h, w, backOff int) {
	p := ptys[id]
	if p == nil {
		return
	}
	ensure()
	off := min(max(backOff, 0), len(p.v.sb))
	base := len(p.v.sb) - off
	for y := 0; y < h && r0+y < rows; y++ {
		if r0+y < 0 {
			continue
		}
		ln := p.v.line(base + y)
		for x := 0; x < w && c0+x < cols; x++ {
			if c0+x < 0 {
				continue
			}
			c := dflt
			if x < len(ln) {
				c = ln[x]
			}
			if c.r < 32 {
				c.r = ' '
			}
			back[(r0+y)*cols+c0+x] = cell{c.r, cellStyle(c)}
		}
	}
}

func ptyGetInfo(id int) ptyInfo {
	p := ptys[id]
	if p == nil {
		return ptyInfo{}
	}
	v := p.v
	info := ptyInfo{
		title: v.title,
		cx:    v.cx,
		cy:    v.cy,
		rows:  v.rows,
		cols:  v.cols,
		curs:  v.curv,
		alt:   v.alt,
		sb:    len(v.sb),
		bell:  v.bell,
	}
	v.bell = false
	return info
}

func ptyText(id int) []string {
	p := ptys[id]
	if p == nil {
		return nil
	}
	return p.v.text()
}

func ptyKill(id int) {
	if p := ptys[id]; p != nil {
		if p.cmd.Process != nil {
			syscall.Kill(-p.cmd.Process.Pid, syscall.SIGHUP)
		}
		p.f.Close()
		delete(ptys, id)
	}
}

func ptyReset() {
	for id, p := range ptys {
		if p.cmd.Process != nil {
			syscall.Kill(-p.cmd.Process.Pid, syscall.SIGHUP)
		}
		p.f.Close()
		delete(ptys, id)
	}
}
