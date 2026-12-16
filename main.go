// byebye-env packs files and folders into one passphrase-encrypted,
// compressed archive, and unpacks it again. The archive is a standard age
// file (https://age-encryption.org) holding a zstd-compressed tar, so it also
// opens without this tool:
//
//	age -d backup.age | tar --zstd -x
//
// A packed .env can be loaded straight into a shell or a command, without
// writing the plaintext back to disk.
//
// The passphrase is read only from the terminal with echo off, never from
// arguments, the environment or a pipe, so it cannot end up in shell
// history, CI logs or an AI agent's context.
package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"filippo.io/age"
	"github.com/klauspost/compress/zstd"
	"golang.org/x/term"
)

// Set at build time with -ldflags "-X main.version=v1.2.3".
var version string

const (
	minPass = 12
	maxEnv  = 1 << 20 // export and run refuse a larger .env
)

// workFactor is the scrypt cost (log2 N) for new archives. 18 is age's own
// default, about a second per guess. Tests lower it.
var workFactor = 18

// ask reads one line from the terminal with echo off. It opens the terminal
// itself, so eval "$(byebye-env export)" still prompts and a pipe can't answer.
var ask = func(prompt string) (string, error) {
	name := "/dev/tty"
	if runtime.GOOS == "windows" {
		name = "CONIN$"
	}
	tty, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil || !term.IsTerminal(int(tty.Fd())) {
		return "", errors.New("no terminal: run byebye-env yourself in a terminal, it takes the passphrase no other way")
	}
	defer tty.Close()
	fmt.Fprint(os.Stderr, prompt)
	b, err := term.ReadPassword(int(tty.Fd()))
	fmt.Fprintln(os.Stderr)
	return string(b), err
}

func info(format string, a ...any) { fmt.Fprintf(os.Stderr, format+"\n", a...) }
func note(format string, a ...any) { fmt.Fprintf(os.Stderr, "byebye-env: "+format+"\n", a...) }

// decryptTo opens an age file with a passphrase.
func decryptTo(f io.Reader, pass string) (io.Reader, error) {
	id, err := age.NewScryptIdentity(pass)
	if err != nil {
		return nil, err
	}
	r, err := age.Decrypt(f, id)
	var wrong *age.NoIdentityMatchError
	if errors.As(err, &wrong) {
		return nil, errors.New("wrong passphrase")
	}
	return r, err
}

// payload is a decrypted, decompressed archive.
type payload struct {
	*bufio.Reader
	isTar bool
	f     *os.File
}

func (p *payload) Close() { p.f.Close() }

// openArchive decrypts name and looks at what is inside. byebye-env writes
// tar+zstd, but any passphrase age file opens: gzip or no compression, and a
// bare file where there is no tar.
func openArchive(name, pass string) (*payload, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	plain, err := decryptTo(f, pass)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	r := bufio.NewReader(plain)
	switch magic, _ := r.Peek(4); {
	case bytes.Equal(magic, []byte{0x28, 0xb5, 0x2f, 0xfd}):
		z, err := zstd.NewReader(r, zstd.WithDecoderMaxMemory(1<<30))
		if err != nil {
			f.Close()
			return nil, err
		}
		r = bufio.NewReader(z)
	case bytes.HasPrefix(magic, []byte{0x1f, 0x8b}):
		z, err := gzip.NewReader(r)
		if err != nil {
			f.Close()
			return nil, err
		}
		r = bufio.NewReader(z)
	}
	head, _ := r.Peek(262)
	return &payload{r, len(head) == 262 && string(head[257:]) == "ustar", f}, nil
}

// askFor asks for the passphrase of archives that must exist.
func askFor(names ...string) (string, error) {
	for _, n := range names {
		if !strings.HasSuffix(n, ".age") {
			return "", fmt.Errorf("%s does not end in .age", n)
		}
		if _, err := os.Stat(n); err != nil {
			return "", err
		}
	}
	return ask("Passphrase: ")
}

// newPassphrase asks once when the answer opens the archive being replaced,
// otherwise it asks again to catch typos and enforces the minimum length.
func newPassphrase(out string) (string, error) {
	pass, err := ask("Passphrase: ")
	if err != nil {
		return "", err
	}
	if f, err := os.Open(out); err == nil {
		_, err := decryptTo(f, pass)
		f.Close()
		if err == nil {
			return pass, nil
		}
		note("that passphrase does not open the existing %s; type it again to replace it under a new passphrase", out)
	}
	if utf8.RuneCountInString(pass) < minPass {
		return "", fmt.Errorf("use at least %d characters; four or five random words work well", minPass)
	}
	again, err := ask("Again: ")
	if err != nil {
		return "", err
	}
	if again != pass {
		return "", errors.New("the two entries differ, nothing written")
	}
	return pass, nil
}

func isEnvName(p string) bool {
	b := filepath.Base(p)
	return strings.HasPrefix(b, ".env") || strings.HasSuffix(b, ".env")
}

// root is the name a packed path gets inside the archive: its last element.
func root(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if b := filepath.Base(abs); b != string(filepath.Separator) && b != "." {
		return b, nil
	}
	return "", fmt.Errorf("cannot pack %s: it has no name", p)
}

func pack(paths []string, out string) error {
	if out == "" {
		if len(paths) > 1 {
			return errors.New("several paths need a name for the archive: -o NAME.age")
		}
		r, err := root(paths[0])
		if err != nil {
			return err
		}
		out = r + ".age"
	}
	if !strings.HasSuffix(out, ".age") {
		return fmt.Errorf("the archive name must end in .age, got %s", out)
	}
	roots := map[string]string{}
	for _, p := range paths {
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		r, err := root(p)
		if err != nil {
			return err
		}
		if prev, dup := roots[r]; dup {
			return fmt.Errorf("%s and %s would both unpack as %s", prev, p, r)
		}
		roots[r] = p
		// A .env that does not parse would fail later in export and run, so stop now.
		if st.Mode().IsRegular() && isEnvName(p) {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			vars, err := parseEnv(b)
			if err != nil {
				return fmt.Errorf("%s: %w; nothing written", p, err)
			}
			for _, v := range vars {
				if strings.Contains(v.Value, "${") {
					note("note: %s:%d: ${...} is kept as written, nothing is expanded", p, v.Line)
				}
			}
		}
		if exec.Command("git", "rev-parse", "--git-dir").Run() == nil {
			if exec.Command("git", "ls-files", "--error-unmatch", "--", p).Run() == nil {
				note("note: %s is tracked by git, so its plaintext is in the history", p)
			} else if exec.Command("git", "check-ignore", "-q", "--", p).Run() != nil {
				note("note: %s is not in .gitignore", p)
			}
		}
	}
	pass, err := newPassphrase(out)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(out), ".byebye-env-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // a no-op after the rename
	rcpt, err := age.NewScryptRecipient(pass)
	if err != nil {
		return err
	}
	rcpt.SetWorkFactor(workFactor)
	enc, err := age.Encrypt(tmp, rcpt)
	if err != nil {
		return err
	}
	zw, _ := zstd.NewWriter(enc)
	tw := tar.NewWriter(zw)
	skip := []string{tmp.Name(), out}
	var files int
	var size int64
	for _, p := range paths {
		r, _ := root(p)
		err := filepath.WalkDir(p, func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			for _, s := range skip { // the archive itself, when it sits in a packed folder
				if si, err := os.Lstat(s); err == nil && os.SameFile(fi, si) {
					return nil
				}
			}
			rel, _ := filepath.Rel(p, file)
			name := path.Join(r, filepath.ToSlash(rel))
			var link string
			switch {
			case fi.Mode()&fs.ModeSymlink != 0:
				if link, err = os.Readlink(file); err != nil {
					return err
				}
			case !fi.IsDir() && !fi.Mode().IsRegular():
				note("skipping %s: not a file, folder or symlink", file)
				return nil
			}
			h, err := tar.FileInfoHeader(fi, link)
			if err != nil {
				return err
			}
			h.Name = name
			if fi.IsDir() {
				h.Name += "/"
			}
			// Keep the mode and time; leave out who owned the file on this machine.
			h.Uid, h.Gid, h.Uname, h.Gname = 0, 0, "", ""
			h.Format = tar.FormatPAX
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			if !fi.Mode().IsRegular() {
				return nil
			}
			f, err := os.Open(file)
			if err != nil {
				return err
			}
			defer f.Close()
			n, err := io.Copy(tw, f)
			files, size = files+1, size+n
			return err
		})
		if err != nil {
			return err
		}
	}
	for _, c := range []io.Closer{tw, zw, enc, tmp} {
		if err := c.Close(); err != nil {
			return err
		}
	}
	os.Chmod(tmp.Name(), 0o644) // CreateTemp makes it 0600; an archive is meant to be shared
	if err := os.Rename(tmp.Name(), out); err != nil {
		return err
	}
	st, _ := os.Stat(out)
	info("packed %s (%s) into %s (%s)", plural(files, "file"), bytesize(size), out, bytesize(st.Size()))
	return nil
}

func unpack(archive, dir string, force bool) error {
	pass, err := askFor(archive)
	if err != nil {
		return err
	}
	p, err := openArchive(archive, pass)
	if err != nil {
		return err
	}
	defer p.Close()
	// os.Root refuses every path that leaves dir, through ".." or through a symlink.
	rt, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer rt.Close()
	create := func(name string, mode fs.FileMode, r io.Reader) error {
		if _, err := rt.Lstat(name); err == nil {
			if !force {
				return fmt.Errorf("%s already exists; move it away or pass -force", filepath.Join(dir, name))
			}
			if err := rt.Remove(name); err != nil {
				return err
			}
		}
		f, err := rt.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, r); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}
	if !p.isTar { // an age file someone made by hand: one bare file
		name := strings.TrimSuffix(filepath.Base(archive), ".age")
		name = strings.TrimSuffix(strings.TrimSuffix(name, ".zst"), ".gz")
		if err := create(name, 0o600, p); err != nil {
			return err
		}
		info("unpacked %s", filepath.Join(dir, name))
		return nil
	}
	var files int
	tr := tar.NewReader(p)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("%s: %w", archive, err)
		}
		name := filepath.FromSlash(path.Clean(h.Name))
		if !filepath.IsLocal(name) {
			return fmt.Errorf("%s holds the unsafe path %q, stopping", archive, h.Name)
		}
		mode := fs.FileMode(h.Mode) & 0o777
		switch h.Typeflag {
		case tar.TypeDir:
			err = rt.MkdirAll(name, mode|0o700)
		case tar.TypeReg:
			if err = rt.MkdirAll(filepath.Dir(name), 0o755); err == nil {
				err = create(name, mode, tr)
			}
			if err == nil {
				rt.Chtimes(name, h.ModTime, h.ModTime)
				files++
			}
		case tar.TypeSymlink:
			if err = rt.MkdirAll(filepath.Dir(name), 0o755); err == nil {
				if _, e := rt.Lstat(name); e == nil && force {
					rt.Remove(name)
				}
				err = rt.Symlink(h.Linkname, name)
			}
		default:
			note("skipping %s: not a file, folder or symlink", h.Name)
		}
		if err != nil {
			return err
		}
	}
	info("unpacked %s from %s", plural(files, "file"), archive)
	return nil
}

func list(archive string) error {
	pass, err := askFor(archive)
	if err != nil {
		return err
	}
	p, err := openArchive(archive, pass)
	if err != nil {
		return err
	}
	defer p.Close()
	if !p.isTar {
		n, err := io.Copy(io.Discard, p)
		fmt.Printf("%10s  (one file, not a tar)\n", bytesize(n))
		return err
	}
	tr := tar.NewReader(p)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", archive, err)
		}
		switch h.Typeflag {
		case tar.TypeReg:
			fmt.Printf("%10s  %s\n", bytesize(h.Size), h.Name)
		case tar.TypeSymlink:
			fmt.Printf("%10s  %s -> %s\n", "", h.Name, h.Linkname)
		default:
			fmt.Printf("%10s  %s\n", "", h.Name)
		}
	}
}

// variables reads the .env files inside the archives, in memory. A later
// archive wins.
func variables(archives []string) ([]envVar, error) {
	pass, err := askFor(archives...)
	if err != nil {
		return nil, err
	}
	var vars []envVar
	for _, a := range archives {
		p, err := openArchive(a, pass)
		if err != nil {
			return nil, err
		}
		var r io.Reader = p
		if p.isTar {
			tr := tar.NewReader(p)
			h, err := tr.Next()
			for err == nil && h.Typeflag != tar.TypeReg {
				h, err = tr.Next()
			}
			if err != nil {
				p.Close()
				return nil, fmt.Errorf("%s holds no file", a)
			}
			r = tr
			defer func() { // more than one file: which one is the .env?
				if h, err := tr.Next(); err == nil {
					note("note: %s holds more than one entry; read only the first file, ignored %s", a, h.Name)
				}
				p.Close()
			}()
		} else {
			defer p.Close()
		}
		b, err := io.ReadAll(io.LimitReader(r, maxEnv+1))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", a, err)
		}
		if len(b) > maxEnv {
			return nil, fmt.Errorf("the file in %s is over 1 MiB, not a .env", a)
		}
		v, err := parseEnv(b)
		if err != nil {
			return nil, fmt.Errorf("the file in %s is not a valid .env: %w", a, err)
		}
		vars = append(vars, v...)
	}
	return vars, nil
}

func export(archives []string) error {
	vars, err := variables(archives)
	if err != nil {
		return err
	}
	if term.IsTerminal(int(os.Stdout.Fd())) {
		note(`printing secrets; to load them, run: eval "$(byebye-env export)"`)
	}
	for _, v := range vars {
		fmt.Printf("export %s=%s\n", v.Key, shellQuote(v.Value))
	}
	return nil
}

// run replaces this process with the command where the OS allows it (Unix),
// so no copy of the secrets stays behind; elsewhere it runs a child and
// exits with its code.
func run(archives, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: byebye-env run [ARCHIVE.age... --] CMD [ARGS]")
	}
	bin, err := exec.LookPath(args[0])
	if err != nil {
		return err
	}
	vars, err := variables(archives)
	if err != nil {
		return err
	}
	env := os.Environ()
	for _, v := range vars {
		env = append(env, v.Key+"="+v.Value) // later entries win
	}
	_ = syscall.Exec(bin, args, env) // returns only if it failed
	c := exec.Command(bin, args[1:]...)
	c.Env, c.Stdin, c.Stdout, c.Stderr = env, os.Stdin, os.Stdout, os.Stderr
	signal.Notify(make(chan os.Signal, 1), os.Interrupt) // Ctrl-C reaches the child; don't exit before it
	if err := c.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			os.Exit(ee.ExitCode())
		}
		return err
	}
	return nil
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func bytesize(n int64) string {
	const units = "KMGT"
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	f, i := float64(n)/1024, 0
	for ; f >= 1024 && i < len(units)-1; i++ {
		f /= 1024
	}
	return fmt.Sprintf("%.1f %ciB", f, units[i])
}

func orDefault(a []string, def string) []string {
	if len(a) == 0 {
		return []string{def}
	}
	return a
}

const usage = `byebye-env packs files and folders into one encrypted, compressed archive.

usage: byebye-env COMMAND [flags] [ARGS]

commands:
  pack [-o OUT.age] [PATH...]     encrypt and compress files and folders (default .env)
  unpack [-C DIR] [ARCHIVE.age]   decrypt into the current folder (default .env.age)
  list [ARCHIVE.age]              show what an archive holds
  export [ARCHIVE.age...]         print a packed .env as export lines: eval "$(byebye-env export)"
  run [ARCHIVE.age... --] CMD     run CMD with a packed .env loaded, without writing a file

The archive is a standard age file with a zstd-compressed tar inside:
  age -d OUT.age | tar --zstd -x
The passphrase is read from the terminal only.

flags:
`

func main() {
	out := flag.String("o", "", "pack: the archive to write (default: the path's name plus .age)")
	dir := flag.String("C", ".", "unpack: the `folder` to unpack into")
	force := flag.Bool("force", false, "unpack: replace files that already exist")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Usage = func() {
		fmt.Fprint(os.Stderr, usage)
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		if bi, ok := debug.ReadBuildInfo(); ok && version == "" {
			version = bi.Main.Version
		}
		fmt.Println("byebye-env", version)
		return
	}
	cmd, args := flag.Arg(0), flag.Args()
	if cmd == "" {
		flag.Usage()
		os.Exit(2)
	}
	args = args[1:]
	if cmd != "run" {
		flag.CommandLine.Parse(args) // flags may also follow the command
		args = flag.Args()
	}
	one := func(def string) string {
		if len(args) > 1 {
			note("%s takes one archive", cmd)
			os.Exit(2)
		}
		return orDefault(args, def)[0]
	}

	var err error
	switch cmd {
	case "pack":
		err = pack(orDefault(args, ".env"), *out)
	case "unpack":
		err = unpack(one(".env.age"), *dir, *force)
	case "list":
		err = list(one(".env.age"))
	case "export":
		err = export(orDefault(args, ".env.age"))
	case "run":
		var archives []string
		if i := slices.Index(args, "--"); i >= 0 {
			archives, args = args[:i], args[i+1:]
		}
		err = run(orDefault(archives, ".env.age"), args)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		note("%v", err)
		os.Exit(1)
	}
}
