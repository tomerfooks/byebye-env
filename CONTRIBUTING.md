# Contributing

Issues and pull requests are both welcome. For anything bigger than a bug fix, open an issue first so we can agree on the approach.

## Setup

```sh
git clone https://github.com/tomerfooks/byebye-env && cd byebye-env
./test/run.sh          # about 20 seconds; needs bash, openssl, git and expect
shellcheck byebye-env test/run.sh
```

The tests run the real script in a pseudo-terminal through `expect` (`test/drive.exp`), answering each prompt in turn. CI runs them on Ubuntu (OpenSSL 3) and macOS (stock bash 3.2 and LibreSSL).

## Rules

A pull request that breaks one of these will be asked to change.

- One file, readable top to bottom. Every line should be easy to check by someone who is about to trust it with their secrets.
- Only `bash` 3.2 features and the tools a stock macOS or Linux has: `openssl`, `git`, coreutils. No other dependencies.
- Every encrypted file made by an earlier version must still decrypt.
- The passphrase comes only from the terminal. No flag, environment variable or pipe supplies it, and it never reaches a command line.
- Decrypted data reaches disk only in the output file the user confirmed and the `mktemp` file that is deleted on exit. A differing file is never overwritten without a yes.
- git: at most one commit, holding only the encrypted file, after a yes. No push, no `.gitignore` edits.

## Style

`shellcheck` clean, and a test in `test/run.sh` for every behavior change. Comments explain why, not what.
