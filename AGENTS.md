# envlock

A single bash script, `envlock`, that encrypts one file with a passphrase through `openssl enc`, or decrypts it back, and can commit the encrypted file alone. User docs are in `README.md`; contributor rules in `CONTRIBUTING.md`. The site is `docs/index.html`, served by GitHub Pages (main, /docs) at https://envlock.cite.co.il. DNS is a proxied CNAME to `tomerfooks.github.io` in the cite.co.il zone (Cloudflare account wpmasterisrael), so TLS terminates at Cloudflare (zone SSL mode flexible) and GitHub never issues its own certificate. Push to main and Pages redeploys.

## Files

- `envlock`: the script. `version=` must match the release tag.
- `test/run.sh`: end-to-end tests. `test/drive.exp` runs the script in a pseudo-terminal and answers each prompt in order.
- `skill/SKILL.md`: the Claude Code skill. Installed locally as a symlink at `~/.claude/skills/envlock`.
- `.github/workflows/ci.yml`: shellcheck, then the tests on Ubuntu (OpenSSL 3) and macOS (bash 3.2, LibreSSL). `release.yml`: on a `v*` tag, checks the version and publishes the script with `SHA256SUMS`.
- `docs/`: the one-page site (`index.html`, `logo.svg`, `CNAME`).

## Commands

```sh
./test/run.sh                       # about 20 seconds
shellcheck envlock test/run.sh
git tag v0.x.y && git push --tags   # release; bump version= first
```

The script reads every answer from `/dev/tty`, so a shell tool call cannot run it. From an agent, use `expect test/drive.exp ./envlock -- ANSWER...`.

## How it works

Encrypted file = `openssl enc -aes-256-cbc -pbkdf2 -iter 600000 -md sha256 -salt` over `BENV1 <name>\n` plus the file's bytes. A file starting with `Salted__` is treated as encrypted and decrypted; anything else is encrypted. The first line checks the passphrase and stores the default output name. Re-encrypting into an existing output requires its passphrase and keeps it untouched when the content is the same. After encrypting, if the output is in a git work tree and has changes, it offers `git commit -- OUTPUT`.

## Rules for changes

- Every file an earlier version made must still decrypt (files from before the name was stored have a bare `BENV1` line).
- The passphrase only from the terminal, to openssl through `-pass fd:3`; never in argv or the environment.
- Plaintext reaches disk only in the confirmed output (mode 600) and the `mktemp` file removed on exit.
- git: one commit of the output alone, after a yes; never push, never touch `.gitignore`.
- bash 3.2 and stock tools only.

## History

Started as `steel`, a personal password vault (`lionjovani/steel`, private). v0.1.0 to v0.3.0 were a Go program: v0.1.0 kept one `.env` as a release asset, v0.2.0 was briefly a general packer on age, v0.3.0 stored `.env` files as age files with git steps (ideas from `tomerfooks/superseal`, private, archived). v0.4.0 replaced it all with this script; the script does not read the age files. v0.5.0 renamed the project from byebye-env to envlock (repo `tomerfooks/byebye-env` became `tomerfooks/envlock`, GitHub redirects the old URLs; byebyeenv.cite.co.il redirects to envlock.cite.co.il through a Cloudflare redirect rule).
