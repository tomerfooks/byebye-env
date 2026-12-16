# byebye-env

Packs files and folders into one passphrase-encrypted, compressed archive and unpacks it. The archive is a standard age file holding a zstd-compressed tar. One Go binary. A packed `.env` can also be loaded into a shell (`export`) or a command (`run`) without writing a file. User docs are in `README.md`; contributor rules in `CONTRIBUTING.md`. The site is `docs/index.html`, served by GitHub Pages (main, /docs) at https://byebyeenv.cite.co.il. DNS is a proxied CNAME to `tomerfooks.github.io` in the cite.co.il zone (Cloudflare account wpmasterisrael), so TLS terminates at Cloudflare (zone SSL mode flexible) and GitHub never issues its own certificate. Push to main and Pages redeploys.

## Files

- `main.go`: prompts, pack, unpack, list, export, run, CLI.
- `dotenv.go`: the `.env` parser. `pack` validates a single `.env*` file with it; `export` and `run` read with it.
- `main_test.go`: round trip, standard-format check, passphrase rules, unsafe and hand-made archives, variables. `dotenv_test.go`: parser cases, errors with line numbers, shell quoting through a real `sh`.
- `Makefile`: `build`, `test`.
- `.github/workflows/ci.yml`: gofmt, vet, test on Linux, macOS, Windows. `release.yml`: on a `v*` tag, builds six binaries with `SHA256SUMS` and creates the GitHub release.
- `docs/`: the one-page site (`index.html`, `logo.svg`, `CNAME`).

## Commands

```sh
make test                         # go vet + go test, about a second
go build .
git tag v0.x.y && git push --tags # release
```

CLI: `byebye-env pack [-o OUT.age] [PATH...] | unpack [-C DIR] [-force] [ARCHIVE] | list [ARCHIVE] | export [ARCHIVE...] | run [ARCHIVE... --] CMD`. Defaults: `.env` and `.env.age`. Flags may come before or after the command, except after `run`.

The passphrase prompt opens `/dev/tty` (`CONIN$` on Windows) and fails without a terminal, so a shell tool call cannot run these commands. To try them from an agent, drive a pseudo-terminal with `expect`. Tests replace the `ask` variable.

## How it works

`OUT.age = age(scrypt passphrase, zstd(tar(files)))`. Work factor 18 (`workFactor`; tests set 10). Tar is PAX, with uid, gid and owner names cleared. Each named path is stored under its last element. `pack` writes a temp file next to the target and renames it.

`openArchive` decrypts, then sniffs: zstd or gzip magic gets decompressed, and `ustar` at offset 257 means tar. Anything else is treated as one bare file, so hand-made age files open too.

`unpack` extracts through `os.Root`, which blocks `..`, absolute paths and writes through symlinks. It creates files with `O_EXCL`; `-force` removes the existing entry first.

`newPassphrase` asks once when the entry opens the archive being replaced; otherwise it requires 12 runes and a second entry.

## Rules for changes

- The archive stays readable by `age -d | tar --zstd -x`.
- No cryptography here; it goes through `filippo.io/age`.
- No flag, environment variable or pipe that supplies the passphrase.
- `unpack` writes only through `os.Root` and never over an existing file without `-force`.
- `export` and `run` keep plaintext in memory.
- Dependencies: standard library, `filippo.io/age`, `github.com/klauspost/compress`, `golang.org/x/term`. Ask before adding another.
- The parser must accept every file it accepted before. Loosening is fine; tightening breaks people's existing `pack`.

## History

Started as `steel`, a personal password vault (`lionjovani/steel`, private). v0.1.0 of this repo stored one `.env` as a GitHub release asset in its own `BYENV1` format with a password and PIN; it is retracted in `go.mod` and has no read path here. `tomerfooks/superseal` (private) is a separate earlier tool with its own `.env.enc` format.
