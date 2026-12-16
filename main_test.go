package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"filippo.io/age"
)

const pass = "correct horse battery"

// answers makes ask return the given lines in order.
func answers(t *testing.T, lines ...string) {
	t.Helper()
	old := ask
	t.Cleanup(func() { ask = old })
	ask = func(string) (string, error) {
		if len(lines) == 0 {
			return "", errors.New("unexpected prompt")
		}
		l := lines[0]
		lines = lines[1:]
		return l, nil
	}
}

func setup(t *testing.T) {
	t.Helper()
	workFactor = 10
	t.Chdir(t.TempDir())
}

func write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func run_(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

const env = "# database\nDATABASE_URL=postgres://app@db/prod\n\nKEY=\"two words\" # note\n"

func TestRoundTrip(t *testing.T) {
	setup(t)
	write(t, ".env", env)
	answers(t, pass, pass)
	if _, err := packAll([]string{".env"}); err != nil {
		t.Fatal(err)
	}
	os.Remove(".env")
	answers(t, pass)
	if err := unpackAll([]string{".env.age"}, false); err != nil {
		t.Fatal(err)
	}
	if read(t, ".env") != env {
		t.Error("the file changed in the round trip")
	}
	if st, _ := os.Stat(".env"); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", st.Mode().Perm())
	}

	// Identical content: nothing to do. Different content: refused unless forced.
	answers(t, pass)
	if err := unpackAll([]string{".env.age"}, false); err != nil {
		t.Errorf("unpack over an identical file: %v", err)
	}
	write(t, ".env", "A=local\n")
	answers(t, pass)
	if err := unpackAll([]string{".env.age"}, false); err == nil || read(t, ".env") != "A=local\n" {
		t.Errorf("unpack overwrote a differing file: %v", err)
	}
	answers(t, pass)
	if err := unpackAll([]string{".env.age"}, true); err != nil || read(t, ".env") != env {
		t.Errorf("forced unpack: %v", err)
	}

	answers(t, "wrong passphrase!")
	if err := unpackAll([]string{".env.age"}, true); err == nil || !strings.Contains(err.Error(), "wrong passphrase") {
		t.Errorf("wrong passphrase: %v", err)
	}
}

// FILE.age is a plain age file holding the .env byte for byte.
func TestStandardFormat(t *testing.T) {
	setup(t)
	write(t, ".env", env)
	answers(t, pass, pass)
	if _, err := packAll([]string{".env"}); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(".env.age")
	defer f.Close()
	id, _ := age.NewScryptIdentity(pass)
	r, err := age.Decrypt(f, id)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(r); err != nil || string(b) != env {
		t.Errorf("got %q, %v", b, err)
	}
}

func TestPassphraseRules(t *testing.T) {
	setup(t)
	write(t, ".env", "A=1\n")
	answers(t, "short")
	if _, err := packAll([]string{".env"}); err == nil || !strings.Contains(err.Error(), "at least 12") {
		t.Errorf("short passphrase: %v", err)
	}
	answers(t, pass, pass+"x")
	if _, err := packAll([]string{".env"}); err == nil || !strings.Contains(err.Error(), "differ") {
		t.Errorf("mismatch: %v", err)
	}
	if _, err := os.Stat(".env.age"); err == nil {
		t.Error("a file was written anyway")
	}
	answers(t, pass, pass)
	if _, err := packAll([]string{".env"}); err != nil {
		t.Fatal(err)
	}
	// Unchanged content keeps the old file, so git sees nothing.
	before := read(t, ".env.age")
	answers(t, pass)
	if changed, err := packAll([]string{".env"}); err != nil || len(changed) != 0 || read(t, ".env.age") != before {
		t.Errorf("unchanged pack rewrote the file: %v %v", changed, err)
	}
	// The passphrase that opens the existing file is asked once.
	write(t, ".env", "A=2\n")
	answers(t, pass)
	if changed, err := packAll([]string{".env"}); err != nil || len(changed) != 1 {
		t.Errorf("update: %v %v", changed, err)
	}
	// A different one has to be typed twice.
	answers(t, "another long passphrase")
	if _, err := packAll([]string{".env"}); err == nil {
		t.Error("a new passphrase replaced the file without confirmation")
	}
}

func TestPackChecks(t *testing.T) {
	setup(t)
	write(t, ".env", "A=1\nB='open\n")
	if _, err := packAll([]string{".env"}); err == nil || !strings.Contains(err.Error(), ".env: line 2") {
		t.Errorf("bad .env: %v", err)
	}
	write(t, "x.age", "")
	if _, err := packAll([]string{"x.age"}); err == nil {
		t.Error("packing a .age file was accepted")
	}
	if err := unpackAll([]string{".env"}, false); err == nil {
		t.Error("unpacking a file without .age was accepted")
	}
}

func TestVariables(t *testing.T) {
	setup(t)
	write(t, ".env", env)
	write(t, ".env.local", "KEY=override\n")
	answers(t, pass, pass, pass)
	if _, err := packAll([]string{".env", ".env.local"}); err != nil {
		t.Fatal(err)
	}
	answers(t, pass)
	vars, err := variables([]string{".env.age", ".env.local.age"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, v := range vars {
		got[v.Key] = v.Value
	}
	if got["DATABASE_URL"] != "postgres://app@db/prod" || got["KEY"] != "override" {
		t.Errorf("got %v", got)
	}
}

func gitRepo(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t", "GIT_CONFIG_GLOBAL": os.DevNull} {
		t.Setenv(k, v)
	}
	remote := filepath.Join(t.TempDir(), "remote.git")
	run_(t, "git", "init", "-q", "--bare", remote)
	run_(t, "git", "init", "-q", "-b", "main")
	run_(t, "git", "remote", "add", "origin", remote)
	write(t, "README", "r")
	run_(t, "git", "add", "README")
	run_(t, "git", "commit", "-q", "-m", "init")
	run_(t, "git", "push", "-q", "-u", "origin", "main")
}

func TestPush(t *testing.T) {
	setup(t)
	gitRepo(t)
	write(t, ".env", env)
	write(t, "staged.txt", "s")
	run_(t, "git", "add", "staged.txt")

	answers(t, pass, pass)
	if err := push([]string{".env"}); err != nil {
		t.Fatal(err)
	}
	files := run_(t, "git", "show", "--name-only", "--format=", "HEAD")
	if strings.TrimSpace(files) != ".env.age\n.gitignore" && strings.TrimSpace(files) != ".gitignore\n.env.age" {
		t.Errorf("commit holds %q", files)
	}
	if run_(t, "git", "rev-parse", "HEAD") != run_(t, "git", "rev-parse", "origin/main") {
		t.Error("not pushed")
	}
	if !strings.Contains(read(t, ".gitignore"), ".env\n") {
		t.Error(".env not in .gitignore")
	}
	if !strings.Contains(run_(t, "git", "status", "--short"), "A  staged.txt") {
		t.Error("the other staged file was committed or unstaged")
	}

	// Nothing changed: no new commit.
	head := run_(t, "git", "rev-parse", "HEAD")
	answers(t, pass)
	if err := push([]string{".env"}); err != nil || run_(t, "git", "rev-parse", "HEAD") != head {
		t.Errorf("an unchanged push made a commit: %v", err)
	}

	// A tracked plaintext file is refused.
	write(t, ".env.prod", "A=1\n")
	run_(t, "git", "add", "-f", ".env.prod")
	if err := push([]string{".env.prod"}); err == nil || !strings.Contains(err.Error(), "tracked by git") {
		t.Errorf("tracked plaintext: %v", err)
	}
}
