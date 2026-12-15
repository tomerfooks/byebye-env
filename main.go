// byebye-env keeps a .env file encrypted in public and gives it back to
// whoever knows the password and PIN. The encrypted vault is a GitHub release
// asset, and a snapshot of it can be embedded at build time. All security
// comes from the password and PIN, none from hiding this code.
package main

import (
	"bufio"
	"cmp"
	"crypto/rand"
	"embed"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/term"
)

//go:embed snapshot
var snapshotFS embed.FS

// embedded is the vault as it was at build time (make build REPO=...), or nil.
var embedded, _ = snapshotFS.ReadFile("snapshot/vault.bin")

// Set at build time: -ldflags "-X main.repo=owner/name -X main.version=v1.2.3".
var repo, version string

var vaultURL = func() string {
	return "https://github.com/" + repo + "/releases/download/vault/vault.bin"
}

// Layout: magic(6) | counter(8) | salt(16) | nonce(24) | ciphertext.
// magic+counter are authenticated as AAD, so the counter can be compared
// without decrypting and cannot be forged.
// Plaintext: length(4) | the .env file byte for byte | zero padding.
const (
	magic       = "BYENV1"
	aadLen      = len(magic) + 8
	hdrLen      = aadLen + 16 + 24
	maxEnv      = 1 << 20
	padTo       = 16 << 10 // pad to a multiple of this to hide the file's size
	minPassword = 12
)

func deriveKey(pw, pin string, salt []byte) []byte {
	// 512 MiB, 3 passes. The PIN goes inside Argon2 so every PIN guess costs a full run.
	return argon2.IDKey([]byte(pw+"\x00"+pin), salt, 3, 512<<10, 4, 32)
}

func counter(blob []byte) uint64 { return binary.BigEndian.Uint64(blob[len(magic):aadLen]) }

func valid(blob []byte) bool { return len(blob) > hdrLen && string(blob[:len(magic)]) == magic }

func seal(pw, pin string, n uint64, env []byte) []byte {
	out := binary.BigEndian.AppendUint64([]byte(magic), n)
	rnd := make([]byte, 16+24) // fresh salt and nonce on every save
	rand.Read(rnd)
	out = append(out, rnd...)
	plain := binary.BigEndian.AppendUint32(nil, uint32(len(env)))
	plain = append(plain, env...)
	plain = append(plain, make([]byte, padTo-len(plain)%padTo)...)
	aead, _ := chacha20poly1305.NewX(deriveKey(pw, pin, rnd[:16]))
	return aead.Seal(out, rnd[16:], plain, out[:aadLen])
}

func open(blob []byte, pw, pin string) ([]byte, error) {
	if !valid(blob) {
		return nil, errors.New("not a vault")
	}
	aead, _ := chacha20poly1305.NewX(deriveKey(pw, pin, blob[aadLen:aadLen+16]))
	plain, err := aead.Open(nil, blob[aadLen+16:hdrLen], blob[hdrLen:], blob[:aadLen])
	if err != nil {
		return nil, errors.New("wrong password or code")
	}
	if n := binary.BigEndian.Uint32(plain); int(n) <= len(plain)-4 {
		return plain[4 : 4+n], nil
	}
	return nil, errors.New("corrupt vault")
}

// unshift recovers the PIN from the typed code: code = (PIN + minute) mod 10^digits.
func unshift(code string, minute int) string {
	v, _ := strconv.Atoi(code)
	mod := 1
	for range code {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", len(code), ((v-minute)%mod+mod)%mod)
}

func digits(s string) bool {
	return len(s) >= 6 && len(s) <= 12 && strings.Trim(s, "0123456789") == ""
}

var stdin = bufio.NewReader(os.Stdin)

// ask reads a secret without echo; when stdin is piped it reads one line.
func ask(label string) string {
	fmt.Fprint(os.Stderr, label)
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) {
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			die(err)
		}
		return string(b)
	}
	s, _ := stdin.ReadString('\n')
	return strings.TrimRight(s, "\r\n")
}

func die(a ...any) {
	fmt.Fprintln(os.Stderr, append([]any{"byebye-env:"}, a...)...)
	os.Exit(1)
}

var errNotFound = errors.New("no vault published yet")

func fetch() ([]byte, error) {
	c := http.Client{Timeout: 20 * time.Second}
	r, err := c.Get(vaultURL())
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	switch r.StatusCode {
	case 200:
		return io.ReadAll(io.LimitReader(r.Body, 64<<20))
	case 404:
		return nil, errNotFound // or a private repo: gh covers that
	}
	return nil, errors.New(r.Status)
}

// ghFetch covers a private repo, where the plain URL returns 404: it needs gh logged in.
var ghFetch = func() ([]byte, error) {
	b, err := exec.Command("gh", "release", "download", "vault", "-p", "vault.bin", "-O", "-", "-R", repo).Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		msg := strings.TrimSpace(string(ee.Stderr))
		if strings.Contains(msg, "release not found") || strings.Contains(msg, "no assets match") {
			return nil, errNotFound
		}
		return nil, fmt.Errorf("gh: %s", msg)
	}
	return b, err
}

func load(offline bool) ([]byte, error) {
	if offline {
		if !valid(embedded) {
			return nil, errors.New("this build has no embedded snapshot")
		}
		fmt.Fprintln(os.Stderr, "byebye-env: offline, using the snapshot from build time (may be stale)")
		return embedded, nil
	}
	b, err := fetch()
	if err != nil {
		g, gerr := ghFetch()
		switch {
		case gerr == nil:
			b, err = g, nil
		case errors.Is(err, errNotFound) && !errors.Is(gerr, errNotFound) && !errors.Is(gerr, exec.ErrNotFound):
			err = gerr // gh is installed but failed: say why
		}
	}
	if errors.Is(err, errNotFound) {
		return nil, fmt.Errorf("%w at github.com/%s (release 'vault', asset vault.bin)", errNotFound, repo)
	}
	if err != nil {
		return nil, fmt.Errorf("cannot fetch the latest vault (%v), refusing to run; -offline uses the built-in snapshot", err)
	}
	if !valid(b) {
		return nil, errors.New("fetched file is not a vault")
	}
	if valid(embedded) && counter(b) < counter(embedded) {
		return nil, errors.New("fetched vault is older than the built-in snapshot (rollback?), refusing to run")
	}
	return b, nil
}

func mustLoad(offline bool) []byte {
	b, err := load(offline)
	if err != nil {
		die(err)
	}
	return b
}

// unlock asks for the password and code and tries the current minute, then
// the one before and after, so typing across a minute boundary still works.
func unlock(blob []byte) (env []byte, pw, pin string) {
	pw = ask("password: ")
	code := ask("code (PIN + current minute): ")
	if !digits(code) {
		die("the code must be 6-12 digits")
	}
	for _, d := range []int{0, -1, 1} {
		pin = unshift(code, time.Now().Add(time.Duration(d)*time.Minute).Minute())
		if env, err := open(blob, pw, pin); err == nil {
			return env, pw, pin
		}
	}
	die("wrong password or code")
	return
}

func newCredentials() (pw, pin string) {
	pw = ask(fmt.Sprintf("new password (%d+ characters): ", minPassword))
	if utf8.RuneCountInString(pw) < minPassword {
		die(fmt.Sprintf("the password must be at least %d characters", minPassword))
	}
	if pw != ask("repeat password: ") {
		die("the two passwords differ")
	}
	pin = ask("new PIN (6-12 digits; you will type it plus the current minute): ")
	if !digits(pin) {
		die("the PIN must be 6-12 digits")
	}
	if pin != ask("repeat PIN: ") {
		die("the two PINs differ")
	}
	return pw, pin
}

func publish(blob []byte) {
	dir, err := os.MkdirTemp("", "byebye-env")
	if err != nil {
		die(err)
	}
	defer os.RemoveAll(dir)
	f := filepath.Join(dir, "vault.bin") // the asset is named after the file
	if err := os.WriteFile(f, blob, 0o600); err != nil {
		die(err)
	}
	gh := func(args ...string) error {
		c := exec.Command("gh", append(args, "-R", repo)...)
		c.Stderr = os.Stderr
		return c.Run()
	}
	if gh("release", "upload", "vault", f, "--clobber") != nil &&
		gh("release", "create", "vault", f, "--title", "vault", "--notes", "Encrypted .env, made by byebye-env.") != nil {
		os.RemoveAll(dir)
		die("upload to", repo, "failed; is gh installed and logged in with write access?")
	}
	fmt.Fprintln(os.Stderr, "byebye-env: published version", counter(blob), "to", repo)
}

func parse(env []byte) []envVar {
	vars, err := parseEnv(env)
	if err != nil {
		die("the vault holds an invalid .env:", err)
	}
	return vars
}

const usage = `byebye-env keeps your .env encrypted on GitHub and gives it back with a password and PIN.

usage: byebye-env [flags] COMMAND

commands:
  lock [FILE]       encrypt FILE (default .env) and publish it
  unlock [FILE]     decrypt into FILE (default .env), comments included
  export            print export lines for your shell: eval "$(byebye-env export)"
  run CMD [ARGS]    run CMD with the variables set, without writing a file
  passwd            change the password and PIN

The code you type is your PIN plus the current minute (PIN 123456 at 10:07
is 123463). The vault lives in the 'vault' release of the repo below.

flags:
`

func main() {
	offline := flag.Bool("offline", false, "use the snapshot embedded at build time, read-only")
	force := flag.Bool("force", false, "let unlock overwrite an existing file")
	repoFlag := flag.String("repo", cmp.Or(os.Getenv("BYEBYE_ENV_REPO"), repo), "GitHub `owner/name` holding the vault (env BYEBYE_ENV_REPO)")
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
	cmd := flag.Arg(0)
	if cmd == "" {
		flag.Usage()
		os.Exit(2)
	}
	flag.CommandLine.Parse(flag.Args()[1:]) // flags may also follow the command
	args := flag.Args()
	file := ".env"
	if len(args) > 0 && cmd != "run" {
		file = args[0]
	}
	if !strings.Contains(" lock unlock export run passwd ", " "+cmd+" ") {
		flag.Usage()
		os.Exit(2)
	}
	repo = *repoFlag
	if repo == "" {
		die("no vault repo: pass -repo owner/name, set BYEBYE_ENV_REPO, or build with make build REPO=owner/name")
	}
	if strings.Count(repo, "/") != 1 {
		die("the repo must look like owner/name, got", repo)
	}
	if *offline && (cmd == "lock" || cmd == "passwd") {
		die(cmd, "needs the latest vault, run it without -offline")
	}

	switch cmd {
	case "lock":
		src, err := os.ReadFile(file)
		if err != nil {
			die(err)
		}
		if len(src) > maxEnv {
			die(file, "is over 1 MiB")
		}
		vars, err := parseEnv(src)
		if err != nil {
			die(file+":", err)
		}
		for _, v := range vars {
			if strings.Contains(v.Value, "${") {
				fmt.Fprintf(os.Stderr, "byebye-env: note: %s:%d: ${...} is kept as written, nothing is expanded\n", file, v.Line)
			}
		}
		n := uint64(1)
		var pw, pin string
		switch blob, err := load(false); {
		case err == nil:
			fmt.Fprintln(os.Stderr, "byebye-env: updating the vault in", repo, "with its current password and PIN")
			_, pw, pin = unlock(blob)
			n = counter(blob) + 1
		case errors.Is(err, errNotFound) && valid(embedded):
			die("this build has a snapshot, but", err, "- refusing to start a new vault")
		case errors.Is(err, errNotFound):
			fmt.Fprintln(os.Stderr, "byebye-env: no vault in", repo, "yet, creating one")
			pw, pin = newCredentials()
		default:
			die(err)
		}
		publish(seal(pw, pin, n, src))
		fmt.Fprintf(os.Stderr, "byebye-env: %d variables locked; you can delete %s now\n", len(vars), file)

	case "unlock":
		if _, err := os.Stat(file); err == nil && !*force {
			die(file, "already exists; pass -force to overwrite it")
		}
		env, _, _ := unlock(mustLoad(*offline))
		if err := os.WriteFile(file, env, 0o600); err != nil {
			die(err)
		}
		fmt.Fprintln(os.Stderr, "byebye-env: wrote", file)

	case "export":
		env, _, _ := unlock(mustLoad(*offline))
		if term.IsTerminal(int(os.Stdout.Fd())) {
			fmt.Fprintln(os.Stderr, `byebye-env: printing secrets; to load them use: eval "$(byebye-env export)"`)
		}
		for _, v := range parse(env) {
			fmt.Printf("export %s=%s\n", v.Key, shellQuote(v.Value))
		}

	case "run":
		if len(args) == 0 {
			die("usage: byebye-env run CMD [ARGS]")
		}
		env, _, _ := unlock(mustLoad(*offline))
		environ := os.Environ()
		for _, v := range parse(env) {
			environ = append(environ, v.Key+"="+v.Value) // later entries win
		}
		os.Exit(run(args, environ))

	case "passwd":
		blob := mustLoad(false)
		env, _, _ := unlock(blob)
		pw, pin := newCredentials()
		publish(seal(pw, pin, counter(blob)+1, env))
	}
}

// run replaces this process with args[0] where the OS allows it (Unix), so no
// copy of the secrets stays behind; elsewhere it runs a child and returns its exit code.
func run(args, environ []string) int {
	path, err := exec.LookPath(args[0])
	if err != nil {
		die(err)
	}
	_ = syscall.Exec(path, args, environ) // returns only if it failed
	c := exec.Command(path, args[1:]...)
	c.Env, c.Stdin, c.Stdout, c.Stderr = environ, os.Stdin, os.Stdout, os.Stderr
	signal.Notify(make(chan os.Signal, 1), os.Interrupt) // Ctrl-C reaches the child; don't die before it
	if err := c.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		die(err)
	}
	return 0
}
