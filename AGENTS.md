# steel

A password vault shipped as one Go binary. The encrypted vault (`vault.bin`) is designed to be safe in public: it is a GitHub release asset, and a snapshot of it is embedded in the binary at build time. Security depends only on the master password and PIN. Nothing in this repo is secret, so do not add obfuscation or hide the source.

## Files

- `main.go` holds the whole program: crypto, prompts, fetch, CLI.
- `main_test.go` covers seal/open, the PIN shift, and fetch/rollback/offline.
- `Makefile` has `build` and `release`. Both take `REPO=owner/name`.
- `vault.bin` is the encrypted vault and is meant to be committed. It is empty until `steel init` runs.
- `steel` and `dist/` are build output.

## Commands

```sh
go vet ./... && go test ./...     # tests take about 5 seconds because Argon2 runs for real
make build REPO=owner/name        # writes ./steel
make release REPO=owner/name      # cross-compiles and uploads to the 'vault' release
```

CLI: `steel [-offline] init | list | get KEY | set KEY | rm KEY`. Prompts read from the terminal without echo. When stdin is piped, each prompt reads one line, which is how to script it.

## How it works

File layout is `magic(6) | counter(8) | salt(16) | nonce(24) | ciphertext`. The magic is `STEEL1`. Magic and counter are passed as AAD, so the counter is readable without the key and cannot be changed.

The key is `Argon2id(password + "\x00" + PIN, salt)` with 3 passes, 512 MiB, 4 threads, 32 bytes out. The cipher is XChaCha20-Poly1305. Every save draws a new salt and nonce. The plaintext is a JSON map of string to string, padded with spaces to a multiple of 16 KB.

The user types `(PIN + current local minute) mod 10^digits`. `unshift` subtracts the minute to get the PIN back, and `unlock` tries the current minute, then the one before, then the one after. The PIN is not stored anywhere.

On each run the binary downloads `https://github.com/<repo>/releases/download/vault/vault.bin` into memory. The repo `lionjovani/steel` is private for now, so that URL returns 404 and the binary falls back to `gh release download`, which needs `gh` logged in to an account with access. If both fail it exits. If the downloaded counter is lower than the embedded snapshot's counter it exits. `-offline` skips the download and uses the embedded snapshot, read-only.

`init`, `set` and `rm` write `./vault.bin` and publish it with `gh release upload vault vault.bin --clobber`, falling back to `gh release create`. The `repo` variable is set at build time with `-ldflags "-X main.repo=owner/name"`.

## Rules for changes

- Changing the file layout, the Argon2 parameters, or the key input makes existing vaults unreadable. If one of those has to change, bump the magic to `STEEL2` and keep a read path for `STEEL1`.
- The PIN must stay inside the Argon2 input. Checking it any other way lets an attacker test PINs without paying for Argon2.
- The binary never replaces its own code. A self-updating binary would let anyone who takes over the GitHub account ship a password stealer. Only the vault is fetched, and it authenticates itself through the AEAD tag.
- Do not add an environment variable or flag that supplies the password or PIN.
- Do not write decrypted data to disk.
- Keep failure closed: no fallback to the snapshot unless the user passes `-offline`.
- Dependencies are the standard library, `golang.org/x/crypto` and `golang.org/x/term`. Ask before adding another.

## Not done yet

- `steel init` has not been run, so the `vault` release has no `vault.bin` yet and `set`/`rm` are untested against GitHub.
- If the repo goes public later, the plain URL starts working and machines without `gh` can read the vault.
- Values are one line, at most 10 KB. Multi-line values such as SSH keys are not supported.
- Two machines editing at the same time: the last upload wins.
