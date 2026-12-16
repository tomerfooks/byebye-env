<p align="center"><img src="docs/logo.svg" width="72" height="72" alt=""></p>

<h1 align="center">byebye-env</h1>

<p align="center">Keep your <code>.env</code> in git, encrypted. Get it back anywhere with a passphrase.</p>

<p align="center">
<a href="https://github.com/tomerfooks/byebye-env/actions/workflows/ci.yml"><img src="https://github.com/tomerfooks/byebye-env/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
<a href="https://github.com/tomerfooks/byebye-env/releases/latest"><img src="https://img.shields.io/github/v/release/tomerfooks/byebye-env" alt="Release"></a>
<a href="https://goreportcard.com/report/github.com/tomerfooks/byebye-env"><img src="https://goreportcard.com/badge/github.com/tomerfooks/byebye-env" alt="Go Report Card"></a>
<a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT"></a>
</p>

<p align="center"><a href="https://byebyeenv.cite.co.il">byebyeenv.cite.co.il</a></p>

---

byebye-env keeps `.env` files in git, encrypted with a passphrase. The plaintext stays on your machine and in `.gitignore`; `.env.age` is committed. After a clone, one command puts the variables back into the file, into your shell, or into a single command.

```console
$ byebye-env push
Passphrase:
Again:
added .env to .gitignore
packed .env -> .env.age
[main 3f2a1c9] Update encrypted env (.env.age)

$ git clone git@github.com:you/app.git && cd app     # on another machine
$ eval "$(byebye-env export)"
Passphrase:
$ echo $DATABASE_URL
postgres://app@db.internal/prod
```

`.env.age` is a standard [age](https://age-encryption.org) file holding your `.env` byte for byte, so it also opens without this tool:

```sh
age -d .env.age > .env
```

Encryption comes from `filippo.io/age`, the reference implementation. byebye-env has no cryptography of its own; it adds the `.env` checks, the git steps and the ways to load the values.

## Install

```sh
go install github.com/tomerfooks/byebye-env@latest
```

Or download a binary for macOS, Linux or Windows from the [latest release](https://github.com/tomerfooks/byebye-env/releases/latest) and check it against `SHA256SUMS`.

## Commands

| Command | What it does |
|---|---|
| `push [FILE...]` | Runs `pack`, then commits only the `.age` files and `.gitignore` and runs `git push`. Anything else you had staged stays staged. No commit when nothing changed. |
| `pack [FILE...]` | Checks `FILE` (default `.env`) and encrypts it to `FILE.age`. Adds `FILE` to `.gitignore` if git doesn't ignore it yet. |
| `unpack [FILE.age...]` | Decrypts back to the file (default `.env.age`), comments included, with mode 0600. Stops if a local file differs, unless you pass `-force`. |
| `export [FILE.age...]` | Prints `export` lines, for `eval "$(byebye-env export)"`. Writes no file. |
| `run [FILE.age... --] CMD` | Runs `CMD` with the variables in its environment. On Unix byebye-env replaces itself with the command, so nothing else keeps the values. With the default `.env.age`, the `--` is optional. |

Several files work in one go and share one passphrase: `byebye-env push .env .env.production`. With `export` and `run`, a later file wins. Flags can come before or after the command; `-version` prints the version.

## The passphrase

byebye-env reads the passphrase from the terminal with echo off and has no flag, environment variable or pipe that supplies it. That keeps it out of shell history, CI logs and the context of an AI coding agent running commands for you. Without a terminal the tool stops.

A new passphrase needs at least 12 characters and is typed twice. Four or five random words work well. When you pack again, the passphrase that opens the existing `.age` file is accepted after one entry. A different one has to be typed twice, which catches a typo before it locks you out. Packing an unchanged `.env` leaves the `.age` file as it is, so git sees no change.

## Git safety

- `pack` refuses a plaintext file that git already tracks, because its secrets are in the history. Run `git rm --cached FILE`, commit, and rotate those secrets.
- `pack` and `unpack` add the plaintext file to `.gitignore` when git doesn't ignore it yet.
- `push` limits its commit to the `.age` files and `.gitignore` with a pathspec, whatever else is staged.

## .env syntax

`pack` parses the file before encrypting it and refuses one that `export` and `run` could not load later. Errors name the line:

```console
$ byebye-env pack
byebye-env: .env: line 12: unterminated "-quoted value; nothing written
```

| You write | You get |
|---|---|
| `# comment` | kept in the file, skipped on export |
| `KEY=value # note` | `value` |
| `KEY=a#b` | `a#b` (a comment needs a space before `#`) |
| `export KEY=1` | `1` |
| `KEY='$literal'` | `$literal`, no escapes |
| `KEY="a\nb"` | two lines; also `\r \t \" \\ \$` |
| quoted value over several lines | kept, so PEM keys work |

Names use letters, digits and `_`. A name set twice is an error. There is no `${VAR}` expansion; `pack` notes any value that contains one.

## Claude Code skill

[`skill/SKILL.md`](skill/SKILL.md) teaches Claude Code to prepare a repo and hand you the one command to run, without ever seeing the passphrase or the plaintext:

```sh
mkdir -p ~/.claude/skills/byebye-env
curl -fsSL https://raw.githubusercontent.com/tomerfooks/byebye-env/main/skill/SKILL.md -o ~/.claude/skills/byebye-env/SKILL.md
```

## envlock: a script for any single file

`envlock` in this repo is a separate bash script that needs only bash and `openssl`, with no Go and no age. It asks for a file (Tab completes, default `.env`), then for an output name. A plain file is encrypted into a binary (default `FILE.enc`); an encrypted one is decrypted, by default back to its original name. It works on any single file, such as a JSON of keys. It touches nothing else: no git, no `.gitignore`.

```sh
curl -fsSL https://raw.githubusercontent.com/tomerfooks/byebye-env/main/envlock -o ~/.local/bin/envlock && chmod +x ~/.local/bin/envlock
envlock
```

The format is `openssl enc -aes-256-cbc -pbkdf2 -iter 600000 -md sha256` over a first line `BENV1 <name>` and the file's bytes, so plain `openssl enc -d` with those options opens it. A wrong passphrase is caught by that first line, but CBC carries no authentication, so a deliberately edited file is not detected. byebye-env's age files are. New passphrases need 12 characters and a second entry; re-packing must use the passphrase that opens the existing output, and an unchanged file leaves the output as it was.

## Security model

Everything rests on the passphrase. Anyone who can read the repo can guess passphrases offline, and scrypt (age's default work factor) makes each guess cost about a second of CPU and 256 MiB of memory. A short passphrase still falls; a long random one does not.

The `.age` file hides the contents. Its size shows roughly how big the `.env` is.

Old versions of `.env.age` stay in git history and still open with the passphrase that made them. Changing the passphrase does not retire them; rotating the secrets does.

Out of scope: a compromised machine, where a keylogger sees the passphrase, and secrets after you load them. `export` leaves values in your shell's environment, `unpack` writes a plaintext file, and `run` is the narrowest of the three.

Report vulnerabilities through [SECURITY.md](SECURITY.md).

## Limits

- Passphrases only. For public-key recipients, use `age` itself.
- A `.env` of up to 1 MiB.
- No merge: two people pushing different `.env.age` versions get a git conflict on a binary file. Unpack both, merge the `.env` by hand, and push again.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). `make test` runs `go vet` and the tests.

## License

[MIT](LICENSE)
