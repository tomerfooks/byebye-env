<p align="center"><img src="docs/logo.svg" width="72" height="72" alt=""></p>

<h1 align="center">byebye-env</h1>

<p align="center">Pack files and folders into one encrypted, compressed archive. Open it anywhere with a passphrase.</p>

<p align="center">
<a href="https://github.com/tomerfooks/byebye-env/actions/workflows/ci.yml"><img src="https://github.com/tomerfooks/byebye-env/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
<a href="https://github.com/tomerfooks/byebye-env/releases/latest"><img src="https://img.shields.io/github/v/release/tomerfooks/byebye-env" alt="Release"></a>
<a href="https://goreportcard.com/report/github.com/tomerfooks/byebye-env"><img src="https://goreportcard.com/badge/github.com/tomerfooks/byebye-env" alt="Go Report Card"></a>
<a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT"></a>
</p>

<p align="center"><a href="https://byebyeenv.cite.co.il">byebyeenv.cite.co.il</a></p>

---

byebye-env is a zip with a password, built from standard parts. `pack` takes a file, several files or whole folders and writes one `.age` file. That file is an [age](https://age-encryption.org) archive with a zstd-compressed tar inside, so it opens with byebye-env or with tools you may already have:

```sh
age -d backup.age | tar --zstd -x
```

The encryption comes from `filippo.io/age`, the reference implementation of the age format. byebye-env contains no cryptography of its own. It adds the packing, the compression, a safe unpacker and some help for `.env` files: a packed `.env` can go straight into your shell or into one command without the plaintext touching the disk.

```console
$ byebye-env pack
Passphrase:
Again:
packed 1 file (412 B) into .env.age (601 B)

$ byebye-env pack -o site.age public/ nginx.conf
Passphrase:
Again:
packed 214 files (38.2 MiB) into site.age (9.6 MiB)

$ eval "$(byebye-env export)"      # on another machine
Passphrase:
$ echo $DATABASE_URL
postgres://app@db.internal/prod
```

## Install

```sh
go install github.com/tomerfooks/byebye-env@latest
```

Or download a binary for macOS, Linux or Windows from the [latest release](https://github.com/tomerfooks/byebye-env/releases/latest) and check it against `SHA256SUMS`.

## Commands

| Command | What it does |
|---|---|
| `pack [-o OUT.age] [PATH...]` | Encrypts and compresses files and folders. With no path it packs `.env` into `.env.age`. One path gets `NAME.age`; several paths need `-o`. |
| `unpack [-C DIR] [-force] [ARCHIVE.age]` | Decrypts into the current folder, or into `DIR`. Default archive: `.env.age`. Existing files are left alone unless you pass `-force`. |
| `list [ARCHIVE.age]` | Shows the names and sizes inside an archive. |
| `export [ARCHIVE.age...]` | Prints a packed `.env` as `export` lines, for `eval "$(byebye-env export)"`. Writes no file. |
| `run [ARCHIVE.age... --] CMD` | Runs `CMD` with a packed `.env` in its environment. On Unix byebye-env replaces itself with the command, so nothing else keeps the values. |

Flags can come before or after the command. `-version` prints the version.

With `export` and `run` you can name several archives, such as `.env.age .env.local.age`; they share one passphrase and a later one wins.

## The passphrase

byebye-env reads the passphrase from the terminal with echo off and has no flag, environment variable or pipe that supplies it. That keeps it out of shell history, CI logs and the context of an AI coding agent that runs commands for you. Without a terminal the tool stops.

A new passphrase needs at least 12 characters and is typed twice. Four or five random words work well. When you pack over an existing archive, the passphrase that opens the old one is accepted after one entry. A different passphrase has to be typed twice, which catches a typo before it locks you out.

## What gets packed

Regular files, folders (including empty ones) and symlinks, with their permissions and modification times. Sockets, devices and other special files are skipped with a note. Owner names and IDs from your machine are left out of the archive.

Each path you name is stored under its last element: `pack ../shared/certs` unpacks as `certs/`. Two paths with the same last element are refused.

Inside a git repository, `pack` tells you when a path you are packing is tracked or missing from `.gitignore`. It does not change either file.

## .env files

When you pack a single file whose name starts with `.env` or ends in `.env`, byebye-env parses it first and refuses a file it could not load later. Errors name the line:

```console
$ byebye-env pack
byebye-env: .env: line 12: unterminated "-quoted value; nothing written
```

The file is stored byte for byte, so `unpack` gives back every comment and blank line. `export` and `run` read it with the same parser:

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

## Format

```
OUT.age = age( passphrase, zstd( tar( your files ) ) )
```

- age v1 with a passphrase (scrypt) recipient at work factor 18, age's default. The payload is ChaCha20-Poly1305 in 64 KiB chunks.
- zstd at the default level.
- tar in PAX format.

`unpack`, `list`, `export` and `run` also open passphrase-protected age files made by hand: a gzip tar, an uncompressed tar, or one bare file. A bare file unpacks under the archive's name without `.age`.

## Security model

Everything rests on the passphrase. Anyone who holds the archive can guess passphrases offline, and scrypt makes each guess cost about a second of CPU and 256 MiB of memory. A short or common passphrase still falls; a long random one does not.

The archive hides file contents, names, sizes and count. Its total size is visible.

Unpacking treats the archive as untrusted, because you may be opening a file someone sent you. Every write goes through Go's `os.Root`, which refuses paths that leave the target folder, whether through `..`, an absolute path or a symlink planted earlier in the same archive. Setuid bits are dropped.

Out of scope: a compromised machine, where a keylogger sees the passphrase, and secrets after you load them. `export` leaves values in your shell's environment, `unpack` writes plaintext files, and `run` is the narrowest of the three.

Report vulnerabilities through [SECURITY.md](SECURITY.md).

## Limits

- Passphrases only. For public keys, use `age` itself.
- No incremental update: `pack` rewrites the whole archive.
- `export` and `run` read one `.env` of up to 1 MiB per archive.
- Extended attributes, ACLs and hard links are not kept.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). `make test` runs `go vet` and the tests.

## License

[MIT](LICENSE)
