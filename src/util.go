package main

import (
	"strings"
	"unicode/utf8"
)

func runeLen(s string) int {
	return utf8.RuneCountInString(s)
}

func runeAt(s string, i int) string {
	r := []rune(s)
	if i < 0 {
		i += len(r)
	}
	if i < 0 || i >= len(r) {
		return ""
	}
	return string(r[i])
}

func runeSlice(s string, start int, end ...int) string {
	r := []rune(s)
	n := len(r)
	if start < 0 {
		start += n
	}
	start = max(0, min(start, n))
	e := n
	if len(end) > 0 {
		e = end[0]
		if e < 0 {
			e += n
		}
		e = max(0, min(e, n))
	}
	if e < start {
		e = start
	}
	return string(r[start:e])
}

func runePad(s string, n int) string {
	r := []rune(s)
	w := max(n, -n)
	if len(r) > w {
		r = r[:w]
	}
	sp := strings.Repeat(" ", w-len(r))
	if n < 0 {
		return sp + string(r)
	}
	return string(r) + sp
}

func runeIdx(s, sub string) int {
	i := strings.Index(s, sub)
	if i < 0 {
		return -1
	}
	return utf8.RuneCountInString(s[:i])
}
