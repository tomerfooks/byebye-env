<p align="center"><img src="docs/logo.svg" width="72" height="72" alt=""></p>

<h1 align="center">byebye-env</h1>

<p align="center">Keep your <code>.env</code> encrypted on GitHub. Get it back anywhere with a password and a PIN.</p>

<p align="center">
<a href="https://github.com/tomerfooks/byebye-env/actions/workflows/ci.yml"><img src="https://github.com/tomerfooks/byebye-env/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
<a href="https://github.com/tomerfooks/byebye-env/releases/latest"><img src="https://img.shields.io/github/v/release/tomerfooks/byebye-env" alt="Release"></a>
<a href="https://goreportcard.com/report/github.com/tomerfooks/byebye-env"><img src="https://goreportcard.com/badge/github.com/tomerfooks/byebye-env" alt="Go Report Card"></a>
<a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT"></a>
</p>

<p align="center"><a href="https://byebyeenv.cite.co.il">byebyeenv.cite.co.il</a></p>

---

byebye-env encrypts a `.env` file with Argon2id and XChaCha20-Poly1305 and publishes the result as a GitHub release asset. On another machine you type the password and a code, and the variables go into your shell or into one command without touching the disk. If you do want the file back, `unlock` writes it byte for byte, comments and blank lines included.

It is one Go binary built from about 550 lines of code. The only dependencies are `golang.org/x/crypto` and `golang.org/x/term`. The encrypted file is meant to be public, so nothing about the design depends on hiding it or this code.

```console
$ byebye-env lock
byebye-env: no vault in you/env yet, creating one
new password (12+ characters):
repeat password:
new PIN (6-12 digits; you will type it plus the current minute):
repeat PIN:
byebye-env: published version 1 to you/env
byebye-env: 7 variables locked; you can delete .env now

$ rm .env
$ eval "$(byebye-env export)"
password:
code (PIN + current minute):
```

## Install

```sh
go install github.com/tomerfooks/byebye-env@latest
```

Or download a binary for macOS, Linux or Windows from the [latest release](https://github.com/tomerfooks/byebye-env/releases/latest) and check it against `SHA256SUMS`.

`lock` and `passwd` upload with the [GitHub CLI](https://cli.github.com), so they need `gh` logged in with write access to the vault repo. Reading a vault from a public repo needs nothing but the network. Reading from a private repo needs `gh` with read access.

## Quick start

```sh
gh repo create you/env --private        # any repo works; one repo holds one vault
export BYEBYE_ENV_REPO=you/env          # or pass -repo you/env each time

cd my-project
byebye-env lock                         # validates .env, encrypts it, uploads it
rm .env
```

Then, on any machine:

```sh
eval "$(byebye-env export)"             # variables in this shell, no file
byebye-env run npm start                # variables in one command only
byebye-env unlock                       # write ./.env back, comments and all
```

Running `lock` again later re-encrypts the current `.env` with the same password and PIN (you type them to prove you have them) and bumps the version.

## Commands

| Command | What it does |
|---|---|
| `lock [FILE]` | Check FILE (default `.env`), encrypt it and upload it. The first run asks for a new password and PIN. |
| `unlock [FILE]` | Decrypt into FILE (default `.env`) with mode 0600. Refuses to overwrite unless you pass `-force`. |
| `export` | Print one `export NAME='value'` line per variable, for `eval "$(byebye-env export)"`. |
| `run CMD [ARGS]` | Run CMD with the variables added to the environment. On Unix byebye-env replaces itself with CMD. |
| `passwd` | Change the password and PIN. The content stays the same. |

| Flag | Meaning |
|---|---|
| `-repo owner/name` | Repo holding the vault. Defaults to `$BYEBYE_ENV_REPO`, then to the repo the binary was built for. |
| `-offline` | Use the snapshot embedded at build time instead of downloading. Read-only. |
| `-force` | Let `unlock` overwrite an existing file. |
| `-version` | Print the version. |

Flags can go before or after the command. Prompts read from the terminal without echo. When stdin is a pipe, each prompt reads one line, which is how you script it.

## The code is your PIN plus the current minute

You never type the PIN itself. You type `(PIN + current minute) mod 10^digits`, keeping the PIN's length. With PIN `123456` at 10:07 you type `123463`; at 10:59 you type `123515`. byebye-env subtracts the minute and also tries the minute before and after, so typing across a minute boundary works.

This keeps the PIN out of shell history, screenshots and the eyes of someone who glances at your screen without noting the time. It is not a second factor: anyone who records the code and the minute can work out the PIN. The PIN is never stored and is checked only inside Argon2, so each guess costs a full key derivation.

## .env syntax

`lock` refuses a file it would not be able to read back, and says which line is wrong:

```console
$ byebye-env lock
byebye-env: .env: line 12: unterminated "-quoted value
```

| Line | Result |
|---|---|
| `# comment` and blank lines | kept in the file, skipped by `export` and `run` |
| `NAME=value` | value trimmed; ` #` (space then `#`) starts a comment, so `a#b` stays `a#b` |
| `export NAME=value` | the `export` prefix is optional |
| `NAME = value` | spaces around `=` are allowed |
| `NAME='literal'` | no escapes; may span lines |
| `NAME="a\nb"` | `\n` `\r` `\t` `\"` `\\` `\$` are decoded; may span lines, so PEM keys work |

Names use letters, digits and `_`, and don't start with a digit, so every name is also a valid shell variable. A name set twice is an error. There is no `${VAR}` expansion: values are used as written, and `lock` prints a note for any value that contains `${`. Files are UTF-8, up to 1 MiB.

## Your own binary

The binaries in this repo's releases know no vault, so they need `-repo` or `BYEBYE_ENV_REPO`. You can also build one tied to your vault:

```sh
git clone https://github.com/tomerfooks/byebye-env && cd byebye-env
make build REPO=you/env       # ./byebye-env
make release REPO=you/env     # every platform, attached to the 'vault' release of you/env
```

`make build` downloads the current vault and embeds it. The embedded copy gives you two things:

- `-offline` works on a machine with no network.
- A rollback check. Each save increments a counter stored in the file's authenticated header. If the downloaded vault's counter is lower than the embedded one, byebye-env refuses to run, so someone who controls the repo cannot quietly serve you an older vault with a secret you have since rotated.

Rebuild after you `lock` if you want the snapshot to keep up.

## How it works

```
vault.bin = "BYENV1" | counter (8) | salt (16) | nonce (24) | ciphertext
plaintext = length (4) | the .env file | zero padding to a multiple of 16 KiB
```

The key is `Argon2id(password + "\x00" + PIN, salt)` with 3 passes, 512 MiB of memory and 4 lanes. The cipher is XChaCha20-Poly1305. The magic and counter are the associated data, so they can be read without the key but not changed. Every save draws a new salt and nonce. Padding hides the file's size to the nearest 16 KiB bucket, so the ciphertext does not reveal how many variables you have.

On every run byebye-env downloads `https://github.com/<repo>/releases/download/vault/vault.bin` into memory. For a private repo that URL returns 404 and byebye-env falls back to `gh release download`. If both fail, it stops. It never falls back to the embedded snapshot unless you pass `-offline`.

## Security model

The vault is safe to publish if your password is strong. An attacker who downloads it has to run Argon2id with 512 MiB for every password and PIN guess. The 12-character minimum is a floor; a random passphrase of five or more words is better.

Someone who takes over the GitHub repo can delete the vault, which locks you out until you use `-offline` or a backup. They can replace it with an older version, which the rollback check catches if your binary's snapshot is newer. They cannot make a vault that opens with your password, so a forged vault fails to decrypt.

byebye-env never updates its own code. Only the vault is downloaded, and it authenticates itself through the AEAD tag. A self-updating binary would let anyone who took over the GitHub account ship a password stealer.

Out of scope: a compromised machine (a keylogger sees the password and the code), and what happens to the secrets after you load them. `export` puts them in your shell's environment, where child processes and other processes of the same user can read them. `unlock` writes a plaintext file. `run` is the narrowest of the three.

See [SECURITY.md](SECURITY.md) to report a vulnerability.

## Limits

- One repo holds one vault. Use a repo per environment, for example `you/env-prod` and `you/env-dev`.
- Two machines locking at the same time: the last upload wins.
- `export` prints POSIX shell syntax. On Windows, use `run` or `unlock`.

## Contributing

Bug reports and pull requests are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first; the short version is `make test`, no new dependencies, and no change to the file format without a new magic.

## License

[MIT](LICENSE)
