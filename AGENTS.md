# byebye-env

Keeps a `.env` file encrypted as a public GitHub release asset and gives it back with a password and PIN. One Go binary. Security depends only on the password and PIN; nothing in this repo is secret, so do not add obfuscation or hide the source. User docs are in `README.md`; contributor rules in `CONTRIBUTING.md`. The site is `docs/index.html`, served by GitHub Pages (main, /docs) at https://byebyeenv.cite.co.il. DNS is a proxied CNAME to `tomerfooks.github.io` in the cite.co.il zone (Cloudflare account wpmasterisrael), so TLS terminates at Cloudflare (zone SSL mode flexible) and GitHub never issues its own certificate. Push to main and Pages redeploys.

## Files

- `main.go`: crypto, prompts, fetch/publish, CLI.
- `dotenv.go`: the `.env` parser that `lock` validates with and `export`/`run` read with.
- `main_test.go`: seal/open, padding, PIN shift, fetch/rollback/offline. `dotenv_test.go`: parser cases, errors with line numbers, shell quoting through a real `sh`.
- `snapshot/`: embedded with `go:embed`. `make build REPO=...` downloads the published vault into `snapshot/vault.bin` (gitignored). Without it the binary has no snapshot.
- `Makefile`: `build`, `release` (personal binaries, need `REPO=owner/name`), `test`.
- `.github/workflows/ci.yml`: gofmt, vet, test on Linux, macOS, Windows. `release.yml`: on a `v*` tag, builds generic binaries (no repo, no snapshot) with `SHA256SUMS` and creates the GitHub release.
- `docs/`: the one-page site (`index.html`, `logo.svg`, `CNAME`).

## Commands

```sh
make test                         # go vet + go test, ~15 s because Argon2 runs at full cost
go build .                        # generic binary, needs -repo or BYEBYE_ENV_REPO
make build REPO=owner/name        # personal binary with the vault embedded
git tag v0.x.y && git push --tags # release
```

CLI: `byebye-env [-repo owner/name] [-offline] [-force] lock [FILE] | unlock [FILE] | export | run CMD... | passwd`. Flags may come before or after the command. Prompts read the terminal without echo; with piped stdin each prompt reads one line.

## How it works

File layout `magic(6) | counter(8) | salt(16) | nonce(24) | ciphertext`, magic `BYENV1`. Magic and counter are AAD. Plaintext is `uint32 length | raw .env bytes | zero padding` to a multiple of 16 KiB, so comments survive byte for byte. Max `.env` size 1 MiB.

Key: `Argon2id(password + "\x00" + PIN, salt)`, 3 passes, 512 MiB, 4 threads, 32 bytes. Cipher XChaCha20-Poly1305. New salt and nonce on every save. Password at least 12 characters (runes).

The user types `(PIN + current minute) mod 10^digits`; `unlock()` tries the current minute, then -1, then +1.

Fetch: `https://github.com/<repo>/releases/download/vault/vault.bin`, then `gh release download` (private repos). `errNotFound` means both said "not there" (HTTP 404 plus gh "release not found"/"no assets match", or gh not installed); only then does `lock` create a new vault, and never if the binary has a snapshot. A fetched counter below the snapshot's is refused. `-offline` uses the snapshot, read-only.

`lock` and `passwd` write the vault to a temp dir and run `gh release upload vault vault.bin --clobber`, falling back to `gh release create`.

## Rules for changes

- Changing the file layout, Argon2 parameters or key input breaks existing vaults. Bump the magic to `BYENV2` and keep a read path for `BYENV1`.
- The PIN stays inside the Argon2 input.
- The binary never replaces its own code; only the vault is fetched.
- No environment variable or flag that supplies the password or PIN.
- Decrypted data goes to disk only via `unlock`, into the named file, mode 0600. No temp files with plaintext.
- Fail closed: no fallback to the snapshot without `-offline`.
- Dependencies: standard library, `golang.org/x/crypto`, `golang.org/x/term`. Ask before adding another.
- The parser must accept every file it accepted before. Loosening is fine; tightening breaks people's existing `lock`.

## History

Started as `steel`, a personal password vault (`lionjovani/steel`, private, superseded). No `STEEL1` vault was ever published, so there is no read path for it.
