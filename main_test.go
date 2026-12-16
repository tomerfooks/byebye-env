package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/klauspost/compress/zstd"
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
	os.MkdirAll(filepath.Dir(name), 0o755)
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

// encryptRaw makes an age file the way the age CLI would.
func encryptRaw(t *testing.T, name string, plain []byte) {
	t.Helper()
	r, _ := age.NewScryptRecipient(pass)
	r.SetWorkFactor(10)
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, r)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(plain)
	w.Close()
	write(t, name, buf.String())
}

func TestRoundTrip(t *testing.T) {
	setup(t)
	write(t, "site/index.html", strings.Repeat("<p>hello</p>\n", 5000))
	write(t, "site/css/a.css", "body{}")
	os.Mkdir("site/empty", 0o755)
	os.Chmod("site/css/a.css", 0o600)
	symlinks := os.Symlink("index.html", "site/link") == nil
	write(t, "notes.txt", "n")

	answers(t, pass, pass)
	if err := pack([]string{"site", "./notes.txt"}, "out.age"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat("out.age"); st.Size() > 5000 {
		t.Errorf("archive is %d bytes, compression did not work", st.Size())
	}

	answers(t, pass)
	if err := unpack("out.age", t.TempDir(), false); err != nil {
		t.Fatal(err)
	}
	os.Mkdir("dst", 0o755)
	answers(t, pass)
	if err := unpack("out.age", "dst", false); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"site/index.html", "site/css/a.css", "notes.txt"} {
		if read(t, f) != read(t, filepath.Join("dst", f)) {
			t.Errorf("%s differs after the round trip", f)
		}
	}
	if st, err := os.Stat("dst/site/empty"); err != nil || !st.IsDir() {
		t.Error("the empty folder is missing")
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat("dst/site/css/a.css"); st.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, want 0600", st.Mode().Perm())
		}
	}
	if symlinks {
		if l, _ := os.Readlink("dst/site/link"); l != "index.html" {
			t.Errorf("symlink points to %q", l)
		}
	}

	// A second unpack must not overwrite, unless forced.
	answers(t, pass)
	if err := unpack("out.age", "dst", false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("unpack over existing files: %v", err)
	}
	write(t, "dst/notes.txt", "changed")
	answers(t, pass)
	if err := unpack("out.age", "dst", true); err != nil || read(t, "dst/notes.txt") != "n" {
		t.Errorf("forced unpack: %v", err)
	}

	answers(t, "wrong passphrase!")
	if err := unpack("out.age", t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "wrong passphrase") {
		t.Errorf("wrong passphrase: %v", err)
	}
}

// Anyone with age, zstd and tar can open an archive without this tool.
func TestStandardFormat(t *testing.T) {
	setup(t)
	write(t, "a.txt", "plain")
	answers(t, pass, pass)
	if err := pack([]string{"a.txt"}, ""); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("a.txt.age")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	id, _ := age.NewScryptIdentity(pass)
	r, err := age.Decrypt(f, id)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zstd.NewReader(r)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(z)
	h, err := tr.Next()
	if err != nil || h.Name != "a.txt" || h.Uname != "" || h.Uid != 0 {
		t.Fatalf("header %+v, %v", h, err)
	}
	if b, _ := io.ReadAll(tr); string(b) != "plain" {
		t.Errorf("content %q", b)
	}
}

func TestPassphraseRules(t *testing.T) {
	setup(t)
	write(t, "a.txt", "1")
	answers(t, "short")
	if err := pack([]string{"a.txt"}, ""); err == nil || !strings.Contains(err.Error(), "at least 12") {
		t.Errorf("short passphrase: %v", err)
	}
	answers(t, pass, pass+"x")
	if err := pack([]string{"a.txt"}, ""); err == nil || !strings.Contains(err.Error(), "differ") {
		t.Errorf("mismatch: %v", err)
	}
	if _, err := os.Stat("a.txt.age"); err == nil {
		t.Error("an archive was written anyway")
	}
	answers(t, pass, pass)
	if err := pack([]string{"a.txt"}, ""); err != nil {
		t.Fatal(err)
	}
	// Updating: the passphrase that opens the old archive is asked once.
	write(t, "a.txt", "2")
	answers(t, pass)
	if err := pack([]string{"a.txt"}, ""); err != nil {
		t.Fatal(err)
	}
	// A different one has to be typed twice.
	answers(t, "another long passphrase")
	if err := pack([]string{"a.txt"}, ""); err == nil {
		t.Error("a new passphrase replaced the archive without confirmation")
	}
}

func TestPackChecks(t *testing.T) {
	setup(t)
	write(t, ".env", "A=1\nB='open\n")
	if err := pack([]string{".env"}, ""); err == nil || !strings.Contains(err.Error(), ".env: line 2") {
		t.Errorf("bad .env: %v", err)
	}
	write(t, "x/a", "1")
	write(t, "y/a", "1")
	if err := pack([]string{"x/a", "y/a"}, "o.age"); err == nil || !strings.Contains(err.Error(), "both unpack") {
		t.Errorf("duplicate names: %v", err)
	}
	if err := pack([]string{"x", "y"}, ""); err == nil {
		t.Error("several paths without -o were accepted")
	}
	// The archive may sit inside the folder it packs.
	answers(t, pass, pass)
	if err := pack([]string{"x"}, "x/self.age"); err != nil {
		t.Fatal(err)
	}
	answers(t, pass)
	if err := unpack("x/self.age", t.TempDir(), false); err != nil {
		t.Fatal(err)
	}
}

func tarOf(entries ...tar.Header) []byte {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	w := tar.NewWriter(z)
	for _, h := range entries {
		h.Mode = 0o644
		h.Size = int64(len(h.Name))
		if h.Typeflag != tar.TypeReg {
			h.Size = 0
		}
		w.WriteHeader(&h)
		if h.Typeflag == tar.TypeReg {
			w.Write([]byte(h.Name))
		}
	}
	w.Close()
	z.Close()
	return buf.Bytes()
}

func TestUnsafeArchives(t *testing.T) {
	setup(t)
	os.Mkdir("dst", 0o755)

	encryptRaw(t, "dotdot.age", tarOf(tar.Header{Name: "../escaped", Typeflag: tar.TypeReg}))
	answers(t, pass)
	if err := unpack("dotdot.age", "dst", false); err == nil {
		t.Error("a ../ path was unpacked")
	}

	encryptRaw(t, "link.age", tarOf(
		tar.Header{Name: "out", Typeflag: tar.TypeSymlink, Linkname: ".."},
		tar.Header{Name: "out/escaped", Typeflag: tar.TypeReg},
	))
	answers(t, pass)
	if err := unpack("link.age", "dst", false); err == nil {
		t.Error("a write through a symlink was unpacked")
	}
	if _, err := os.Stat("escaped"); err == nil {
		t.Error("a file was written outside the target folder")
	}
}

// Archives made by hand with age open too: gzip tar, or one bare file.
func TestForeignArchives(t *testing.T) {
	setup(t)
	encryptRaw(t, "hand.tar.gz.age", tarOf(tar.Header{Name: "dir/file", Typeflag: tar.TypeReg}))
	answers(t, pass)
	if err := unpack("hand.tar.gz.age", ".", false); err != nil || read(t, "dir/file") != "dir/file" {
		t.Errorf("gzip tar: %v", err)
	}
	encryptRaw(t, "secret.txt.age", []byte("bare"))
	answers(t, pass)
	if err := unpack("secret.txt.age", ".", false); err != nil || read(t, "secret.txt") != "bare" {
		t.Errorf("bare file: %v", err)
	}
}

func TestVariables(t *testing.T) {
	setup(t)
	write(t, ".env", "# comment\nA=1\nB=\"two words\"\n")
	write(t, ".env.local", "A=override\n")
	answers(t, pass, pass, pass, pass)
	if err := pack([]string{".env"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := pack([]string{".env.local"}, ""); err != nil {
		t.Fatal(err)
	}
	encryptRaw(t, "bare.env.age", []byte("C=3\n"))

	answers(t, pass)
	vars, err := variables([]string{".env.age", ".env.local.age", "bare.env.age"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, v := range vars {
		got[v.Key] = v.Value
	}
	if got["A"] != "override" || got["B"] != "two words" || got["C"] != "3" {
		t.Errorf("got %v", got)
	}

	// The comment survives a round trip to a file.
	os.Mkdir("dst", 0o755)
	answers(t, pass)
	if err := unpack(".env.age", "dst", false); err != nil || read(t, "dst/.env") != read(t, ".env") {
		t.Errorf("unpack .env: %v", err)
	}

	encryptRaw(t, "junk.age", []byte("not an env file\n"))
	answers(t, pass)
	if _, err := variables([]string{"junk.age"}); err == nil {
		t.Error("an invalid .env was accepted")
	}
	if _, err := variables([]string{"missing.age"}); err == nil {
		t.Error("a missing archive was accepted")
	}
}
