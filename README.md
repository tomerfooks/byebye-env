<p align="center"><img src="docs/logo.svg" width="72" height="72" alt=""></p>

<h1 align="center">byebye-env</h1>

<p align="center">Encrypt a <code>.env</code>, a JSON of keys, or any single file with a passphrase. One bash script on top of <code>openssl</code>.</p>

<p align="center">
<a href="https://github.com/tomerfooks/byebye-env/actions/workflows/ci.yml"><img src="https://github.com/tomerfooks/byebye-env/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
<a href="https://github.com/tomerfooks/byebye-env/releases/latest"><img src="https://img.shields.io/github/v/release/tomerfooks/byebye-env" alt="Release"></a>
<a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT"></a>
</p>

<p align="center"><a href="https://byebyeenv.cite.co.il">byebyeenv.cite.co.il</a></p>

---

byebye-env is a single bash script of about 60 lines that you can read before you run it. It asks which file you mean. If the file is plain, it encrypts it into a binary file. If it is a file it encrypted earlier, it decrypts it back. It needs nothing beyond `bash` and `openssl`, which macOS and Linux already have.

```console
$ byebye-env
File [.env]: ../DevOps/keys.json
Output [../DevOps/keys.json.enc]:
Passphrase:
Again:
packed ../DevOps/keys.json -> ../DevOps/keys.json.enc
Commit ../DevOps/keys.json.enc? [y/N] y
committed ../DevOps/keys.json.enc (not pushed)

$ rm ../DevOps/keys.json        # later, or on another machine
$ byebye-env
File [.env]: ../DevOps/keys.json.enc
Passphrase:
Output [../DevOps/keys.json]:
unpacked ../DevOps/keys.json.enc -> ../DevOps/keys.json
```

## Install

```sh
curl -fsSL https://github.com/tomerfooks/byebye-env/releases/latest/download/byebye-env -o ~/.local/bin/byebye-env
chmod +x ~/.local/bin/byebye-env
```

Any folder on your `PATH` works. The release also has a `SHA256SUMS` file to check the download against, or you can copy [`byebye-env`](byebye-env) from this repo by hand.

## What it does

Run `byebye-env` with no arguments, or `byebye-env FILE` to make `FILE` the suggested answer. The prompts use readline, so Tab completes paths, and `~` and paths dragged into the terminal work.

To encrypt, give it a plain file. It asks for an output name (default `FILE.enc`) and a passphrase. A new passphrase needs at least 12 characters and a second entry to rule out typos. If the output already exists, the passphrase must open it, so you can't replace it under a different one by accident. If the content hasn't changed, the output is left as it was and git sees no change.

To decrypt, give it the encrypted file. It asks for the passphrase, then for an output name. The default is the original file name, which is stored inside the encrypted file, so `vault.bin` comes back as `keys.json`. The file is written with mode 600. If a different file already has that name, it asks before overwriting.

When the encrypted file sits in a git repository and has changes, byebye-env asks `Commit FILE.enc? [y/N]`. Yes commits that one file and nothing else: whatever else you had staged stays staged. It never pushes. If git already tracks the plaintext file, it warns you, because the plaintext is then in the repository's history.

That is all it does with git. It doesn't edit `.gitignore`, push, or touch any other file. Keep the plaintext out of git yourself, for example with a line in `.gitignore`.

## The format

The output is exactly what this openssl command produces:

```sh
openssl enc -aes-256-cbc -pbkdf2 -iter 600000 -md sha256 -salt
```

The plaintext it encrypts is one line, `BENV1 <original name>`, followed by your file's exact bytes. That first line is how byebye-env tells a wrong passphrase from a right one and remembers the name. Without the script, plain openssl gets your file back:

```sh
openssl enc -d -aes-256-cbc -pbkdf2 -iter 600000 -md sha256 -in keys.json.enc | tail -n +2 > keys.json
```

Files move freely between OpenSSL 3 on Linux and the LibreSSL that ships with macOS; CI runs the tests on both.

## Security

Everything rests on the passphrase. Anyone who has the encrypted file can guess passphrases offline. PBKDF2-SHA256 with 600,000 iterations (the OWASP recommendation) slows each guess, but a GPU still tries many per second. Twelve characters is the minimum the script accepts, not a safe length; four or five random words are.

The passphrase never appears in a command line, an environment variable or a file. The script reads it from the terminal with echo off and hands it to openssl through a pipe.

`openssl enc` has no authenticated mode. A wrong passphrase is caught by the first-line check, but a deliberate edit to the encrypted file is not detected, and you would decrypt altered bytes. If an attacker can change your files, use a tool with authenticated encryption such as [age](https://age-encryption.org).

While it works, the script keeps decrypted data in a temporary file from `mktemp`, readable only by you, and deletes it on exit.

Old versions of an encrypted file stay in git history and still open with the passphrase that made them. Changing the passphrase does not retire them; rotating the secrets does.

Out of scope: a compromised machine, where a keylogger can see the passphrase, and the plaintext file once it is decrypted.

Report vulnerabilities through [SECURITY.md](SECURITY.md).

## Requirements and limits

- bash 3.2 or later, and an openssl or LibreSSL with `-pbkdf2`: current macOS and Linux distributions have both. On Windows, use WSL or Git Bash; neither is tested in CI.
- One file at a time. To encrypt a folder, make a tar of it first.
- Passphrases only, no public keys.

## Earlier versions

Up to v0.3.0 byebye-env was a Go program that stored `.env` files as age files. Those releases are still on the [releases page](https://github.com/tomerfooks/byebye-env/releases), and their `.env.age` files open with `age -d`. The script does not read them.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). `./test/run.sh` runs the tests.

## License

[MIT](LICENSE)
