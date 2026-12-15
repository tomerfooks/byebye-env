package main

import (
	"os/exec"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestParseEnv(t *testing.T) {
	src := "\uFEFF# comment\r\n" +
		"PLAIN=hello world   \n" +
		"  export EXPORTED=1\n" +
		"SPACED = around the equals sign\n" +
		"EMPTY=\n" +
		"ONLY_COMMENT= # nothing here\n" +
		"INLINE=value # comment\n" +
		"HASH=a#b\n" +
		"URL=https://example.com/?q=1&r=2\n" +
		"SINGLE='it is $literal \\n'\n" +
		"DOUBLE=\"tab\\there \\\"quoted\\\" \\\\ \\$HOME\" # trailing comment\n" +
		"MULTI=\"-----BEGIN KEY-----\nabc\n-----END KEY-----\"\n" +
		"MULTI_SINGLE='line 1\nline 2'\n" +
		"_under9=x\n" +
		"export=a variable named export\n"
	vars, err := parseEnv([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, v := range vars {
		got[v.Key] = v.Value
	}
	want := map[string]string{
		"PLAIN":        "hello world",
		"EXPORTED":     "1",
		"SPACED":       "around the equals sign",
		"EMPTY":        "",
		"ONLY_COMMENT": "",
		"INLINE":       "value",
		"HASH":         "a#b",
		"URL":          "https://example.com/?q=1&r=2",
		"SINGLE":       `it is $literal \n`,
		"DOUBLE":       "tab\there \"quoted\" \\ $HOME",
		"MULTI":        "-----BEGIN KEY-----\nabc\n-----END KEY-----",
		"MULTI_SINGLE": "line 1\nline 2",
		"_under9":      "x",
		"export":       "a variable named export",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if vars[len(vars)-1].Line != 18 {
		t.Fatal("line numbers must count the lines of multi-line values, got", vars[len(vars)-1].Line)
	}
}

func TestParseEnvErrors(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"A=1\nJUST_A_WORD\n", "line 2: expected NAME=value"},
		{"A=1\nexport B\n", "line 2: expected NAME=value"},
		{"MY-KEY=1", `line 1: "MY-KEY" is not a valid name`},
		{"1KEY=1", `line 1: "1KEY" is not a valid name`},
		{"=1", `line 1: "" is not a valid name`},
		{"A=1\n\nA=2", "line 3: A is already set on line 1"},
		{"A=\"open\nB=2\n", "line 1: unterminated \"-quoted value"},
		{"A='open", "line 1: unterminated '-quoted value"},
		{"A=\"x\" y", "line 1: unexpected text after the closing quote"},
		{"A='x\ny' z", "line 2: unexpected text after the closing quote"},
		{"A=1\nB=\x00", "line 2: contains a NUL byte"},
		{"A=\xff", "not UTF-8 text"},
	} {
		_, err := parseEnv([]byte(c.src))
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%q: got %v, want %q", c.src, err, c.want)
		}
	}
}

// TestShellQuote runs the export lines through a real shell.
func TestShellQuote(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	values := []string{"", "plain", "it's", `"double" $HOME ${X} $(id) ` + "`id`", "a\nb\tc", `back\slash'`}
	script := ""
	for i, v := range values {
		script += "export V" + string(rune('0'+i)) + "=" + shellQuote(v) + "\n"
	}
	for i := range values {
		script += `printf '%s\0' "$V` + string(rune('0'+i)) + `"` + "\n"
	}
	out, err := exec.Command("sh", "-c", script).Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if !reflect.DeepEqual(got, values) {
		t.Fatalf("got %q want %q", got, values)
	}
}
