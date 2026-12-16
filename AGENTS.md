# byebye-env

Keeps `.env` files in git, encrypted with a passphrase: `FILE.age` is committed, the plaintext stays local and gitignored. `FILE.age` is a standard age file holding the `.env` byte for byte. One Go binary. The variables come back into the file (`unpack`), the shell (`export`) or one command (`run`). User docs are in `README.md`; contributor rules in `CONTRIBUTING.md`. The site is `docs/index.html`, served by GitHub Pages (main, /docs) at https://byebyeenv.cite.co.il. DNS is a proxied CNAME to `tomerfooks.github.io` in the cite.co.il zone (Cloudflare account wpmasterisrael), so TLS terminates at Cloudflare (zone SSL mode flexible) and GitHub never issues its own certificate. Push to main and Pages redeploys.

## Files

- `main.go`: prompts, encrypt/open, pack, push, unpack, export, run, CLI.
- `dotenv.go`: the `.env` parser. `pack` validates with it; `export` and `run` read with it.
- `main_test.go`: round trip, standard-format check, passphrase rules, pack checks, variables, push into a local bare remote. `dotenv_test.go`: parser cases, errors with line numbers, shell quoting through a real `sh`.
- `skill/SKILL.md`: the Claude Code skill. Installed locally as a symlink at `~/.claude/skills/byebye-env`.
- `envlock`: standalone bash + openssl script that encrypts or decrypts any single file, asking for input and output names. Not part of the Go binary; no git steps by design.
- `Makefile`: `build`, `test`.
- `.github/workflows/ci.yml`: gofmt, vet, test on Linux, macOS, Windows. `release.yml`: on a `v*` tag, builds six binaries with `SHA256SUMS` and creates the GitHub release.
- `docs/`: the one-page site (`index.html`, `logo.svg`, `CNAME`).

## Commands

```sh
make test                         # go vet + go test, a few seconds
go build .
git tag v0.x.y && git push --tags # release
```

CLI: `byebye-env [-force] push|pack [FILE...] | unpack|export [FILE.age...] | run [FILE.age... --] CMD`. Defaults `.env` and `.env.age`. Flags may come before or after the command, except after `run`.

The passphrase prompt opens `/dev/tty` (`CONIN$` on Windows) and fails without a terminal, so a shell tool call cannot run these commands. To try them from an agent, drive a pseudo-terminal with `expect`. Tests replace the `ask` variable.

## How it works

`FILE.age = age(scrypt passphrase, raw .env bytes)`, work factor 18 (`workFactor`; tests set 10). `pack` parses the file first, refuses tracked plaintext, adds it to `.gitignore`, and keeps the old `.age` when the decrypted content is identical, so git sees no change.

`newPassphrase` asks once when the entry opens an existing `FILE.age`; otherwise it requires 12 runes and a second entry. `push` commits with a pathspec of the `.age` files and `.gitignore`, then `git push`.

## Rules for changes

- `FILE.age` stays readable by `age -d`.
- No cryptography here; it goes through `filippo.io/age`.
- No flag, environment variable or pipe that supplies the passphrase.
- Decrypted data reaches disk only through `unpack`, mode 0600, never over a differing file without `-force`.
- Dependencies: standard library, `filippo.io/age`, `golang.org/x/term`. Ask before adding another.
- The parser must accept every file it accepted before. Loosening is fine; tightening breaks people's existing `pack`.

## History

Started as `steel`, a personal password vault (`lionjovani/steel`, private). v0.1.0 of this repo stored one `.env` as a GitHub release asset in its own `BYENV1` format with a password and PIN; it is retracted in `go.mod` and has no read path here. v0.2.0 was briefly a general file and folder packer (tar+zstd in age); v0.3.0 went back to `.env` only. The git steps and the skill come from `tomerfooks/superseal` (private, archived), whose `.env.enc` format byebye-env does not read.
