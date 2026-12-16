// byebye-env keeps .env files in git, encrypted with a passphrase. The
// plaintext stays local and gitignored; FILE.age is committed. On another
// machine the variables go back into the file, into your shell, or into one
// command.
//
// Each FILE.age is a standard age file (https://age-encryption.org) holding
// the .env byte for byte, so it also opens without this tool:
//
//	age -d .env.age > .env
//
// The passphrase is read only from the terminal with echo off, never from
// arguments, the environment or a pipe, so it cannot end up in shell
// history, CI logs or an AI agent's context.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"filippo.io/age"
	"golang.org/x/term"
)

// Set at build time with -ldflags "-X main.version=v1.2.3".
var version string

const (
	minPass = 12
	maxEnv  = 1 << 20
)

// workFactor is the scrypt cost (log2 N) for new files. 18 is age's own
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

func encrypt(plain []byte, pass string) ([]byte, error) {
	r, err := age.NewScryptRecipient(pass)
	if err != nil {
		return nil, err
	}
	r.SetWorkFactor(workFactor)
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, r)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(plain); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// open decrypts an age file with a passphrase.
func open(name, pass string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	id, err := age.NewScryptIdentity(pass)
	if err != nil {
		return nil, err
	}
	r, err := age.Decrypt(f, id)
	var wrong *age.NoIdentityMatchError
	if errors.As(err, &wrong) {
		return nil, fmt.Errorf("%s: wrong passphrase", name)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	b, err := io.ReadAll(io.LimitReader(r, maxEnv+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if len(b) > maxEnv {
		return nil, fmt.Errorf("%s holds more than 1 MiB, not a .env", name)
	}
	return b, nil
}

// newPassphrase asks once when the answer opens an existing FILE.age,
// otherwise it asks again to catch typos and enforces the minimum length.
func newPassphrase(files []string) (string, error) {
	pass, err := ask("Passphrase: ")
	if err != nil {
		return "", err
	}
	for _, f := range files {
		if _, err := os.Stat(f + ".age"); err == nil {
			if _, err := open(f+".age", pass); err == nil {
				return pass, nil
			}
			note("that passphrase does not open %s.age; type it again to replace it under a new passphrase", f)
			break
		}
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

func inRepo() bool { return exec.Command("git", "rev-parse", "--git-dir").Run() == nil }

// untracked refuses plaintext that git already tracks.
func untracked(file string) error {
	if inRepo() && exec.Command("git", "ls-files", "--error-unmatch", "--", file).Run() == nil {
		return fmt.Errorf("%s is tracked by git; run `git rm --cached %s`, commit, and rotate its secrets, since they are in the history", file, file)
	}
	return nil
}

// ignore adds plaintext to .gitignore when git would not ignore it yet.
func ignore(file string) error {
	if !inRepo() || exec.Command("git", "check-ignore", "-q", "--", file).Run() == nil {
		return nil
	}
	old, _ := os.ReadFile(".gitignore")
	f, err := os.OpenFile(".gitignore", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if len(old) > 0 && !bytes.HasSuffix(old, []byte("\n")) {
		f.WriteString("\n")
	}
	if _, err := f.WriteString(strings.TrimPrefix(file, "./") + "\n"); err != nil {
		return err
	}
	info("added %s to .gitignore", file)
	return nil
}

// packAll checks and encrypts each file to FILE.age and returns the ones it changed.
func packAll(files []string) ([]string, error) {
	plains := make([][]byte, len(files))
	for i, f := range files {
		if strings.HasSuffix(f, ".age") {
			return nil, fmt.Errorf("%s is already encrypted; name the plaintext file", f)
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		if len(b) > maxEnv {
			return nil, fmt.Errorf("%s is over 1 MiB, not a .env", f)
		}
		vars, err := parseEnv(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w; nothing written", f, err)
		}
		for _, v := range vars {
			if strings.Contains(v.Value, "${") {
				note("note: %s:%d: ${...} is kept as written, nothing is expanded", f, v.Line)
			}
		}
		if err := untracked(f); err != nil {
			return nil, err
		}
		plains[i] = b
	}
	pass, err := newPassphrase(files)
	if err != nil {
		return nil, err
	}
	var changed []string
	for i, f := range files {
		if err := ignore(f); err != nil {
			return nil, err
		}
		out := f + ".age"
		// Same content: keep the old file, so git sees no change.
		if cur, err := open(out, pass); err == nil && bytes.Equal(cur, plains[i]) {
			info("%s is unchanged", out)
			continue
		}
		b, err := encrypt(plains[i], pass)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return nil, err
		}
		info("packed %s -> %s", f, out)
		changed = append(changed, out)
	}
	return changed, nil
}

func git(args ...string) error {
	c := exec.Command("git", args...)
	c.Stdout, c.Stderr = os.Stderr, os.Stderr
	return c.Run()
}

func push(files []string) error {
	if !inRepo() {
		return errors.New("not inside a git repository")
	}
	outs, err := packAll(files)
	if err != nil {
		return err
	}
	if len(outs) == 0 {
		info("nothing changed, nothing to commit")
		return nil
	}
	paths := outs
	if _, err := os.Stat(".gitignore"); err == nil {
		paths = append(paths, ".gitignore")
	}
	if err := git(append([]string{"add", "--"}, paths...)...); err != nil {
		return err
	}
	// The pathspec limits the commit to these files, whatever else is staged.
	msg := "Update encrypted env (" + strings.Join(outs, ", ") + ")"
	if err := git(append([]string{"commit", "-q", "-m", msg, "--"}, paths...)...); err != nil {
		return errors.New("git commit failed (a hook may have refused it); the .age files are written")
	}
	return git("push")
}

// openAll asks once and decrypts every FILE.age.
func openAll(names []string) ([][]byte, error) {
	for _, n := range names {
		if !strings.HasSuffix(n, ".age") {
			return nil, fmt.Errorf("%s does not end in .age", n)
		}
		if _, err := os.Stat(n); err != nil {
			return nil, err
		}
	}
	pass, err := ask("Passphrase: ")
	if err != nil {
		return nil, err
	}
	var out [][]byte
	for _, n := range names {
		b, err := open(n, pass)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

func unpackAll(names []string, force bool) error {
	plains, err := openAll(names)
	if err != nil {
		return err
	}
	for i, n := range names {
		f := strings.TrimSuffix(n, ".age")
		if cur, err := os.ReadFile(f); err == nil {
			if bytes.Equal(cur, plains[i]) {
				info("%s is up to date", f)
				continue
			}
			if !force {
				return fmt.Errorf("%s exists and differs from %s; move it away or pass -force, nothing overwritten", f, n)
			}
		}
		if err := untracked(f); err != nil {
			return err
		}
		if err := ignore(f); err != nil {
			return err
		}
		if err := os.WriteFile(f, plains[i], 0o600); err != nil {
			return err
		}
		os.Chmod(f, 0o600) // WriteFile keeps the mode of a file it overwrites
		info("unpacked %s -> %s", n, f)
	}
	return nil
}

// variables reads the files in memory; a later file wins.
func variables(names []string) ([]envVar, error) {
	plains, err := openAll(names)
	if err != nil {
		return nil, err
	}
	var vars []envVar
	for i, p := range plains {
		v, err := parseEnv(p)
		if err != nil {
			return nil, fmt.Errorf("%s holds an invalid .env: %w", names[i], err)
		}
		vars = append(vars, v...)
	}
	return vars, nil
}

func export(names []string) error {
	vars, err := variables(names)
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
func run(names, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: byebye-env run [FILE.age... --] CMD [ARGS]")
	}
	bin, err := exec.LookPath(args[0])
	if err != nil {
		return err
	}
	vars, err := variables(names)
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

func orDefault(a []string, def string) []string {
	if len(a) == 0 {
		return []string{def}
	}
	return a
}

const usage = `byebye-env keeps .env files in git, encrypted with a passphrase.

usage: byebye-env [-force] COMMAND [FILES]

commands:
  push [FILE...]           pack, then commit only the .age files and .gitignore, and git push
  pack [FILE...]           check FILE (default .env) and encrypt it to FILE.age
  unpack [FILE.age...]     decrypt back to the file (default .env.age), comments included
  export [FILE.age...]     print export lines: eval "$(byebye-env export)"
  run [FILE.age... --] CMD run CMD with the variables set, without writing a file

FILE.age is a standard age file: age -d .env.age > .env also works.
The passphrase is read from the terminal only. Several files share one
passphrase; with export and run, a later file wins.

flags:
`

func main() {
	force := flag.Bool("force", false, "let unpack overwrite a file that differs")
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

	var err error
	switch cmd {
	case "push":
		err = push(orDefault(args, ".env"))
	case "pack":
		_, err = packAll(orDefault(args, ".env"))
	case "unpack":
		err = unpackAll(orDefault(args, ".env.age"), *force)
	case "export":
		err = export(orDefault(args, ".env.age"))
	case "run":
		var names []string
		if i := slices.Index(args, "--"); i >= 0 {
			names, args = args[:i], args[i+1:]
		}
		err = run(orDefault(names, ".env.age"), args)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		note("%v", err)
		os.Exit(1)
	}
}
