# Contributing

Thanks for helping. Issues and pull requests are both welcome; for anything bigger than a bug fix, open an issue first so we can agree on the approach.

## Setup

```sh
git clone https://github.com/tomerfooks/byebye-env && cd byebye-env
make test        # go vet + go test; about 15 seconds because Argon2 runs at full cost
```

`go build .` gives you a binary that needs `-repo owner/name`. To try the whole flow, create a throwaway private repo with `gh repo create you/env-test --private`.

## Rules

These keep existing vaults readable and the security story simple. A pull request that breaks one will be asked to change.

- Changing the file layout, the Argon2 parameters or the key input makes existing vaults unreadable. If one has to change, bump the magic (`BYENV1` to `BYENV2`) and keep a read path for the old one.
- The PIN stays inside the Argon2 input. Checking it any other way would let an attacker test PINs without paying for Argon2.
- The binary never replaces its own code. Only the vault is downloaded.
- No environment variable or flag that supplies the password or PIN.
- Decrypted data reaches the disk only through `unlock`, into the file the user named.
- Failure stays closed: no fallback to the embedded snapshot unless the user passes `-offline`.
- Dependencies are the standard library, `golang.org/x/crypto` and `golang.org/x/term`. Ask in an issue before adding one.

## Style

`gofmt`, `go vet`, and a test for every behavior change. Comments say why, not what. Keep it small: if a feature needs a lot of code, it probably belongs outside this tool.
