// steel: a password vault in one binary. The encrypted vault is public
// (GitHub release asset + a snapshot embedded at build time); all security
// comes from the master password and PIN, none from hiding this code.
package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/term"
)

//go:embed vault.bin
var embedded []byte // snapshot at build time; empty before first init

var repo = "lionjovani/steel" // set at build: -ldflags "-X main.repo=you/steel"

var vaultURL = func() string {
	return "https://github.com/" + repo + "/releases/download/vault/vault.bin"
}

// Layout: magic(6) | counter(8) | salt(16) | nonce(24) | ciphertext.
// magic+counter are authenticated as AAD, so the counter can be compared
// without decrypting and cannot be forged.
const (
	magic    = "STEEL1"
	aadLen   = len(magic) + 8
	hdrLen   = aadLen + 16 + 24
	maxValue = 10 << 10
	padTo    = 16 << 10 // plaintext padded to a multiple of this, hides entry count/sizes
)

func deriveKey(pw, pin string, salt []byte) []byte {
	// 512 MiB, 3 passes. The PIN goes inside Argon2 so every PIN guess costs a full run.
	return argon2.IDKey([]byte(pw+"\x00"+pin), salt, 3, 512<<10, 4, 32)
}

func counter(blob []byte) uint64 { return binary.BigEndian.Uint64(blob[len(magic):aadLen]) }

func valid(blob []byte) bool { return len(blob) > hdrLen && string(blob[:len(magic)]) == magic }

func seal(pw, pin string, n uint64, kv map[string]string) []byte {
	out := binary.BigEndian.AppendUint64([]byte(magic), n)
	rnd := make([]byte, 16+24) // fresh salt and nonce on every save
	rand.Read(rnd)
	out = append(out, rnd...)
	plain, _ := json.Marshal(kv)
	plain = append(plain, bytes.Repeat([]byte(" "), padTo-len(plain)%padTo)...)
	aead, _ := chacha20poly1305.NewX(deriveKey(pw, pin, rnd[:16]))
	return aead.Seal(out, rnd[16:], plain, out[:aadLen])
}

func open(blob []byte, pw, pin string) (map[string]string, error) {
	if !valid(blob) {
		return nil, errors.New("not a vault")
	}
	aead, _ := chacha20poly1305.NewX(deriveKey(pw, pin, blob[aadLen:aadLen+16]))
	plain, err := aead.Open(nil, blob[aadLen+16:hdrLen], blob[hdrLen:], blob[:aadLen])
	if err != nil {
		return nil, errors.New("wrong password or code")
	}
	kv := map[string]string{}
	return kv, json.Unmarshal(plain, &kv)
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

// ask reads a secret without echo; falls back to a plain line when piped.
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
	fmt.Fprintln(os.Stderr, append([]any{"steel:"}, a...)...)
	os.Exit(1)
}

func fetch() ([]byte, error) {
	c := http.Client{Timeout: 20 * time.Second}
	r, err := c.Get(vaultURL())
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, errors.New(r.Status)
	}
	return io.ReadAll(io.LimitReader(r.Body, 64<<20))
}

// ghFetch covers a private repo, where the plain URL returns 404: it needs gh logged in.
var ghFetch = func() ([]byte, error) {
	return exec.Command("gh", "release", "download", "vault", "-p", "vault.bin", "-O", "-", "-R", repo).Output()
}

func load(offline bool) ([]byte, error) {
	if offline {
		if !valid(embedded) {
			return nil, errors.New("this build has no embedded snapshot")
		}
		fmt.Fprintln(os.Stderr, "steel: offline, using the snapshot from build time (may be stale)")
		return embedded, nil
	}
	b, err := fetch()
	if err != nil {
		if g, gerr := ghFetch(); gerr == nil {
			b, err = g, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("cannot fetch the latest vault (%w), refusing to run; -offline uses the built-in snapshot", err)
	}
	if !valid(b) {
		return nil, errors.New("fetched file is not a vault")
	}
	if valid(embedded) && counter(b) < counter(embedded) {
		return nil, errors.New("fetched vault is older than the built-in snapshot (rollback?), refusing to run")
	}
	return b, nil
}

func unlock(blob []byte) (kv map[string]string, pw, pin string) {
	pw = ask("password: ")
	code := ask("code (PIN + current minute): ")
	if !digits(code) {
		die("code must be 6-12 digits")
	}
	for _, d := range []int{0, -1, 1} { // tolerate typing across a minute boundary
		pin = unshift(code, time.Now().Add(time.Duration(d)*time.Minute).Minute())
		if kv, err := open(blob, pw, pin); err == nil {
			return kv, pw, pin
		}
	}
	die("wrong password or code")
	return
}

func save(blob []byte) {
	if err := os.WriteFile("vault.bin", blob, 0o600); err != nil {
		die(err)
	}
	gh := func(args ...string) error {
		c := exec.Command("gh", append(args, "-R", repo)...)
		c.Stderr = os.Stderr
		return c.Run()
	}
	if gh("release", "upload", "vault", "vault.bin", "--clobber") != nil &&
		gh("release", "create", "vault", "vault.bin", "--title", "vault", "--notes", "encrypted vault") != nil {
		die("saved ./vault.bin but upload failed; upload it to release 'vault' of", repo, "yourself")
	}
	fmt.Fprintln(os.Stderr, "saved and published, version", counter(blob))
}

func main() {
	offline := flag.Bool("offline", false, "use the snapshot embedded at build time instead of fetching")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: steel [-offline] init | list | get KEY | set KEY | rm KEY")
		os.Exit(2)
	}
	flag.Parse()
	cmd, key := flag.Arg(0), flag.Arg(1)
	if cmd == "" || (key == "") != (cmd == "init" || cmd == "list") {
		flag.Usage()
	}

	if cmd == "init" {
		if st, err := os.Stat("vault.bin"); err == nil && st.Size() > 0 {
			die("vault.bin already exists here, not overwriting it")
		}
		pw := ask("new password (16+ characters): ")
		if len(pw) < 16 || pw != ask("repeat password: ") {
			die("password too short or the two entries differ")
		}
		pin := ask("new PIN (6-12 digits, without the minute): ")
		if !digits(pin) || pin != ask("repeat PIN: ") {
			die("PIN must be 6-12 digits and the two entries must match")
		}
		save(seal(pw, pin, 1, map[string]string{}))
		return
	}

	blob, err := load(*offline)
	if err != nil {
		die(err)
	}
	kv, pw, pin := unlock(blob)
	switch cmd {
	case "list":
		keys := make([]string, 0, len(kv))
		for k := range kv {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Println(strings.Join(keys, "\n"))
		return
	case "get":
		v, ok := kv[key]
		if !ok {
			die("no such key")
		}
		fmt.Println(v)
		return
	case "set":
		v := ask("value: ")
		if len(v) > maxValue {
			die("value is over 10 KB")
		}
		kv[key] = v
	case "rm":
		delete(kv, key)
	default:
		flag.Usage()
	}
	if *offline {
		die("edits need the latest vault, run without -offline")
	}
	save(seal(pw, pin, counter(blob)+1, kv))
}
