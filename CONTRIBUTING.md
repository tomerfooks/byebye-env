# Contributing

Issues and pull requests are both welcome. For anything bigger than a bug fix, open an issue first so we can agree on the approach.

## Setup

```sh
git clone https://github.com/tomerfooks/byebye-env && cd byebye-env
make test        # go vet + go test, a few seconds; needs git
```

The tests replace the terminal prompt with canned answers. To try the real prompts, run `go build .` and use the binary in a terminal.

## Rules

A pull request that breaks one of these will be asked to change.

- `FILE.age` stays a standard age file holding the `.env` byte for byte, so `age -d` always opens it.
- No cryptography in this repository. Encryption goes through `filippo.io/age`.
- No flag, environment variable or pipe that supplies the passphrase.
- `unpack` never overwrites a differing file without `-force`, and `push` commits only the `.age` files and `.gitignore`.
- `export` and `run` keep decrypted data in memory.
- The `.env` parser must accept every file it accepted before. Loosening is fine; tightening breaks someone's `pack`.
- Dependencies are the standard library, `filippo.io/age` and `golang.org/x/term`. Ask in an issue before adding one.

## Style

`gofmt`, `go vet`, and a test for every behavior change. Comments explain why the code does something. Keep it small: a feature that needs a lot of code probably belongs in another tool.
