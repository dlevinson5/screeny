package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var validSessName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

type sess struct {
	name       string
	ln         net.Listener
	mu         sync.Mutex
	conn       net.Conn
	kin        chan []byte
	rows, cols int
}

type sessEntry struct {
	name     string
	attached bool
	pid      int
}

var ss *sess

func sessDir() string {
	d := os.Getenv("SCREENY_SESSION_DIR")
	if d == "" {
		d = fmt.Sprintf("/tmp/screeny-%d", os.Getuid())
	}
	os.MkdirAll(d, 0o700)
	return d
}

func sessPath(name string) string {
	return filepath.Join(sessDir(), name+".sock")
}

type swapW struct{}

func (swapW) Write(p []byte) (int, error) {
	ss.mu.Lock()
	c := ss.conn
	ss.mu.Unlock()
	if c != nil {
		c.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if _, err := c.Write(p); err != nil {
			ss.drop(c, "")
		}
	}
	return len(p), nil
}

type swapR struct{ left []byte }

func (r *swapR) Read(p []byte) (int, error) {
	if len(r.left) == 0 {
		r.left = <-ss.kin
	}
	n := copy(p, r.left)
	r.left = r.left[n:]
	return n, nil
}

func (s *sess) drop(c net.Conn, msg string) {
	s.mu.Lock()
	active := s.conn == c
	if active {
		s.conn = nil
	}
	s.mu.Unlock()
	if msg != "" {
		c.SetWriteDeadline(time.Now().Add(time.Second))
		io.WriteString(c, leaveSeq+msg+"\r\n")
	}
	c.Close()
}

func (s *sess) accept() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.hello(c)
	}
}

func (s *sess) push(k string) {
	select {
	case keys <- k:
	default:
	}
}

func (s *sess) hello(c net.Conn) {
	r := bufio.NewReader(c)
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	line, _ := r.ReadString('\n')
	c.SetReadDeadline(time.Time{})
	f := strings.Fields(line)
	switch {
	case len(f) == 1 && f[0] == "status":
		s.mu.Lock()
		st := map[bool]string{true: "detached", false: "attached"}[s.conn == nil]
		s.mu.Unlock()
		fmt.Fprintf(c, "%s %d\n", st, os.Getpid())
		c.Close()
		return
	case len(f) == 1 && f[0] == "quit":
		io.WriteString(c, "ok\n")
		c.Close()
		s.push("quit")
		return
	case len(f) == 3 && f[0] == "attach":
		s.mu.Lock()
		old := s.conn
		s.conn = c
		s.rows, s.cols = atoi(f[1]), atoi(f[2])
		s.mu.Unlock()
		if old != nil {
			s.drop(old, "[detached: attached from another terminal]")
		}
		s.push("attach")
	default:
		c.Close()
		return
	}
	for {
		var h [3]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			break
		}
		p := make([]byte, int(h[1])<<8|int(h[2]))
		if _, err := io.ReadFull(r, p); err != nil {
			break
		}
		if h[0] == 'k' {
			s.kin <- p
		} else if h[0] == 'z' && len(p) == 4 {
			s.mu.Lock()
			s.rows, s.cols = int(p[0])<<8|int(p[1]), int(p[2])<<8|int(p[3])
			s.mu.Unlock()
			s.push("resize")
		}
	}
	s.drop(c, "")
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func (s *sess) size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rows, s.cols
}

func (s *sess) away() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn == nil
}

func sessStatus(name string) (attached bool, pid int, ok bool) {
	c, err := net.DialTimeout("unix", sessPath(name), time.Second)
	if err != nil {
		return
	}
	defer c.Close()
	io.WriteString(c, "status\n")
	c.SetReadDeadline(time.Now().Add(time.Second))
	line, _ := bufio.NewReader(c).ReadString('\n')
	f := strings.Fields(line)
	if len(f) != 2 {
		return
	}
	return f[0] == "attached", atoi(f[1]), true
}

func sessQuit(name string) error {
	c, err := net.DialTimeout("unix", sessPath(name), time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	if _, err := io.WriteString(c, "quit\n"); err != nil {
		return err
	}
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return err
	}
	if strings.TrimSpace(line) != "ok" {
		return fmt.Errorf("unexpected response %q", strings.TrimSpace(line))
	}
	return nil
}

func sessCleanup() {
	if ss == nil {
		return
	}
	ss.mu.Lock()
	c := ss.conn
	ss.mu.Unlock()
	if c != nil {
		ss.drop(c, "[screeny is terminating]")
	}
	ss.ln.Close()
	os.Remove(sessPath(ss.name))
	ss = nil
}

type joinDisplay struct {
	mu     sync.Mutex
	out    io.Writer
	tail   string
	active bool
}

func (d *joinDisplay) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	n, err := d.out.Write(p)
	s := d.tail + string(p[:n])
	for i := 0; i < len(s); i++ {
		if strings.HasPrefix(s[i:], kittyEnter) && i+len(kittyEnter) > len(d.tail) {
			d.active = true
		} else if strings.HasPrefix(s[i:], kittyLeave) && i+len(kittyLeave) > len(d.tail) {
			d.active = false
		}
	}
	d.tail = s[max(0, len(s)-len(kittyEnter)+1):]
	return n, err
}

func (d *joinDisplay) leave() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.active {
		io.WriteString(d.out, leaveSeq)
		d.active = false
	} else {
		io.WriteString(d.out, leaveUISeq)
	}
}

func sessJoin(name string) error {
	c, err := net.Dial("unix", sessPath(name))
	if err != nil {
		return fmt.Errorf("no session named %q (%v)", name, err)
	}
	updateSize()
	fmt.Fprintf(c, "attach %d %d\n", rows, cols)
	saved := stty("-g")
	stty("raw", "-echo")
	display := &joinDisplay{out: os.Stdout}
	var wm sync.Mutex
	send := func(t byte, p []byte) {
		wm.Lock()
		defer wm.Unlock()
		c.Write(append([]byte{t, byte(len(p) >> 8), byte(len(p))}, p...))
	}
	done := func(code int) {
		stty(saved)
		display.leave()
		os.Exit(code)
	}
	go func() {
		b := make([]byte, 128)
		for {
			n, err := os.Stdin.Read(b)
			if n > 0 {
				send('k', b[:n])
			}
			if err != nil {
				c.Close()
				return
			}
		}
	}()
	w := make(chan os.Signal, 1)
	signal.Notify(w, syscall.SIGWINCH)
	go func() {
		for range w {
			updateSize()
			send('z', []byte{byte(rows >> 8), byte(rows), byte(cols >> 8), byte(cols)})
		}
	}()
	q := make(chan os.Signal, 1)
	signal.Notify(q, syscall.SIGTERM, syscall.SIGHUP)
	go func() { <-q; done(1) }()
	io.Copy(display, c)
	done(0)
	return nil
}

// sessNew returns: ("daemon", nil) inside the daemon; ("attached", nil) never returns; ("started", nil) when detached; ("", err) on failure.
func sessNew(name string, attach bool) (string, error) {
	if !validSessName.MatchString(name) {
		return "", fmt.Errorf("bad session name %q (letters, digits, - _; start with a letter or digit)", name)
	}
	if os.Getenv("SCREENY_DAEMON") == name {
		path := sessPath(name)
		if _, _, up := sessStatus(name); up {
			return "", fmt.Errorf("session %s already exists", name)
		}
		os.Remove(path)
		ln, err := net.Listen("unix", path)
		if err != nil {
			return "", err
		}
		ss = &sess{name: name, ln: ln, kin: make(chan []byte, 64), rows: 24, cols: 80}
		out, in = swapW{}, &swapR{}
		go ss.accept()
		return "daemon", nil
	}
	if _, _, up := sessStatus(name); up {
		return "", fmt.Errorf("session %s already exists (attach with its -r option)", name)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dn, _ := os.Open(os.DevNull)
	lg, _ := os.OpenFile(filepath.Join(sessDir(), name+".log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Env = append(os.Environ(), "SCREENY_DAEMON="+name)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = dn, lg, lg
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	for i := 0; i < 100; i++ {
		if _, _, up := sessStatus(name); up {
			if attach {
				if err := sessJoin(name); err != nil {
					return "", err
				}
				return "attached", nil
			}
			return "started", nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return "", fmt.Errorf("session did not start (see %s)", filepath.Join(sessDir(), name+".log"))
}

func sessList() []sessEntry {
	fs, _ := filepath.Glob(filepath.Join(sessDir(), "*.sock"))
	var l []sessEntry
	for _, f := range fs {
		n := strings.TrimSuffix(filepath.Base(f), ".sock")
		if at, pid, up := sessStatus(n); up {
			l = append(l, sessEntry{name: n, attached: at, pid: pid})
		} else {
			os.Remove(f)
		}
	}
	return l
}

func sessDetach() {
	if ss != nil {
		ss.mu.Lock()
		c := ss.conn
		ss.mu.Unlock()
		if c != nil {
			ss.drop(c, "[detached from "+ss.name+"]")
		}
	}
}

func sessOff() bool {
	return ss != nil && ss.away()
}
