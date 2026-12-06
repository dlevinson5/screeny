package main

import (
	"fmt"
	"os"
	"strings"
)

type exitErr int

func hasSess(l []sessEntry, name string) bool {
	for _, s := range l {
		if s.name == name {
			return true
		}
	}
	return false
}

func runCLI(args []string) int {
	defer func() {
		tty(false)
		sessCleanup()
		ptyReset()
	}()
	var exitCode int
	func() {
		defer func() {
			if x := recover(); x != nil {
				if c, ok := x.(exitErr); ok {
					exitCode = int(c)
					return
				}
				panic(x)
			}
		}()

		a1 := ""
		if len(args) > 0 {
			a1 = args[0]
		}
		if a1 == "-h" || a1 == "--help" {
			fmt.Fprintln(out, "usage: screeny [-S name] [-dm] [-n] [command ...]   start a session (-dm detached, -n no session)")
			fmt.Fprintln(out, "       screeny -ls            list sessions")
			fmt.Fprintln(out, "       screeny -r [name]      reattach (-R: or start one)")
			fmt.Fprintln(out, "In a session: F1 help, F10 menu, F2 new window, F12 detach.")
			return
		}
		if a1 == "-v" {
			fmt.Fprintf(out, "screeny %s (go)\n", ver)
			return
		}
		if a1 == "-ls" || a1 == "-list" {
			l := sessList()
			if len(l) == 0 {
				fmt.Fprintln(out, "No sessions.")
			}
			for _, s := range l {
				st := "Detached"
				if s.attached {
					st = "Attached"
				}
				fmt.Fprintf(out, "  %s  (%s)\n", s.name, st)
			}
			return
		}
		if a1 == "-r" || a1 == "-R" || a1 == "-x" || a1 == "-dr" || a1 == "-D" {
			l := sessList()
			rn := ""
			if len(args) > 1 {
				rn = args[1]
			}
			if rn == "" && len(l) == 1 {
				rn = l[0].name
			}
			if rn == "" && len(l) > 1 {
				fmt.Fprintln(out, "Several sessions, say which one: screeny -r name")
				for _, s := range l {
					fmt.Fprintf(out, "  %s\n", s.name)
				}
				exitCode = 1
				return
			}
			if rn != "" {
				if err := sessJoin(rn); err != nil {
					fmt.Fprintf(os.Stderr, "screeny: %v\n", err)
					exitCode = 1
				}
				return
			}
			if a1 != "-R" {
				fmt.Fprintln(out, "There is no screen to be resumed.")
				exitCode = 1
				return
			}
			args = args[1:]
		}

		sn := ""
		dm := false
		nd := false
		cmd := ""
		for i := 0; i < len(args); {
			v := args[i]
			switch v {
			case "-S":
				if i+1 < len(args) {
					sn = args[i+1]
					i += 2
				} else {
					fmt.Fprintln(os.Stderr, "screeny: -S requires a session name")
					exitCode = 1
					return
				}
			case "-dm", "-d", "-m":
				dm = true
				i++
			case "-n":
				nd = true
				i++
			default:
				cmd = strings.Join(args[i:], " ")
				i = len(args)
			}
		}

		if !nd {
			dn := os.Getenv("SCREENY_DAEMON")
			if dn != "" {
				sn = dn
			}
			if sn == "" {
				l := sessList()
				sn = "main"
				for k := 2; hasSess(l, sn); k++ {
					sn = fmt.Sprintf("main%d", k)
				}
			}
			r, err := sessNew(sn, !dm)
			if err != nil {
				fmt.Fprintf(os.Stderr, "screeny: %v\n", err)
				exitCode = 1
				return
			}
			if r != "daemon" {
				fmt.Fprintf(out, "[screeny session %s started, detached]\n", sn)
				return
			}
			NM = sn
		}

		runEventLoop(cmd)
	}()
	return exitCode
}

func main() {
	os.Exit(runCLI(os.Args[1:]))
}
