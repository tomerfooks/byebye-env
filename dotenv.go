package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

type envVar struct {
	Key, Value string
	Line       int
}

type syntaxError struct {
	Line int
	Msg  string
}

func (e *syntaxError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

// parseEnv reads a .env file. pack runs it on a .env before encrypting, so a packed .env
// always parses. Supported:
//
//	# comment                 blank lines and comment lines are kept as written
//	KEY=value                 unquoted: trimmed, " #" starts a comment
//	export KEY=value          the export prefix is optional
//	KEY='literal'             single quotes: no escapes, may span lines
//	KEY="a\nb"                double quotes: \n \r \t \" \\ \$, may span lines
//
// There is no ${VAR} expansion: values are used as written.
func parseEnv(src []byte) ([]envVar, error) {
	if !utf8.Valid(src) {
		return nil, errors.New("not UTF-8 text")
	}
	if i := bytes.IndexByte(src, 0); i >= 0 {
		return nil, &syntaxError{bytes.Count(src[:i], []byte("\n")) + 1, "contains a NUL byte"}
	}
	s := strings.TrimPrefix(string(src), "\uFEFF")
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	var vars []envVar
	seen := map[string]int{}
	for i := 0; i < len(lines); i++ {
		n := i + 1
		fail := func(line int, format string, a ...any) ([]envVar, error) {
			return nil, &syntaxError{line, fmt.Sprintf(format, a...)}
		}
		l := strings.TrimLeft(lines[i], " \t")
		if l == "" || l[0] == '#' {
			continue
		}
		if rest, ok := strings.CutPrefix(l, "export"); ok && rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
			l = strings.TrimLeft(rest, " \t")
		}
		key, val, ok := strings.Cut(l, "=")
		if !ok {
			return fail(n, "expected NAME=value")
		}
		key = strings.TrimRight(key, " \t")
		if !validName(key) {
			return fail(n, "%q is not a valid name: use letters, digits and _, and do not start with a digit", key)
		}
		if first, dup := seen[key]; dup {
			return fail(n, "%s is already set on line %d", key, first)
		}
		seen[key] = n

		val = strings.TrimLeft(val, " \t")
		var value string
		if val != "" && (val[0] == '"' || val[0] == '\'') {
			q, body := val[0], val[1:]
			end := closingQuote(body, q)
			for end < 0 { // the value continues on the next line
				if i++; i == len(lines) {
					return fail(n, "unterminated %c-quoted value", q)
				}
				body += "\n" + lines[i]
				end = closingQuote(body, q)
			}
			value = body[:end]
			if tail := strings.TrimLeft(body[end+1:], " \t"); tail != "" && tail[0] != '#' {
				return fail(i+1, "unexpected text after the closing quote: %q", tail)
			}
			if q == '"' {
				value = unescape(value)
			}
		} else {
			value = val
			for j := 0; j < len(val); j++ {
				if val[j] == '#' && (j == 0 || val[j-1] == ' ' || val[j-1] == '\t') {
					value = val[:j]
					break
				}
			}
			value = strings.TrimRight(value, " \t")
		}
		vars = append(vars, envVar{key, value, n})
	}
	return vars, nil
}

func validName(s string) bool {
	for i, c := range s {
		if c != '_' && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return s != ""
}

// closingQuote returns the index of the quote that ends body, or -1.
// Inside double quotes a backslash escapes the next byte.
func closingQuote(body string, q byte) int {
	for i := 0; i < len(body); i++ {
		switch {
		case body[i] == q:
			return i
		case q == '"' && body[i] == '\\':
			i++
		}
	}
	return -1
}

func unescape(s string) string {
	return strings.NewReplacer(`\n`, "\n", `\r`, "\r", `\t`, "\t", `\"`, `"`, `\\`, `\`, `\$`, `$`).Replace(s)
}

// shellQuote makes s safe to paste into a POSIX shell.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
