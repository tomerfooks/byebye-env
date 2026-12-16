---
name: byebye-env
description: Encrypt a .env, a JSON of keys or any single file with a passphrase into a binary file, optionally commit only that encrypted file, or decrypt it back after cloning. Use this whenever the user wants to store, back up, sync or commit env files, API keys or secrets in a git repo, says "byebye-env", "encrypt my .env", "encrypt this keys file", "restore the env on this machine", or asks how to get their secrets onto a new machine, even if they don't name the tool.
---

# byebye-env

`byebye-env` is a bash script on top of `openssl`. It asks which file to use. A plain file is encrypted into a binary file (default `FILE.enc`); an encrypted one is decrypted, by default back to its original name. After encrypting, if the output is in a git repo, it asks whether to commit that one file. It never pushes and never edits `.gitignore`.

The passphrase never passes through you. The script reads every answer, the passphrase included, from the terminal, so your shell tool cannot run it. Don't ask the user for their passphrase, don't put it in a command, and don't try to feed it another way. Your part is preparing things, handing the user one command for their own terminal, and checking the result.

Don't read the plaintext secret files either.

## Encrypt and commit

1. Make sure the script exists: `command -v byebye-env`. If not:
   `curl -fsSL https://github.com/tomerfooks/byebye-env/releases/latest/download/byebye-env -o ~/.local/bin/byebye-env && chmod +x ~/.local/bin/byebye-env`
2. Look around without opening secret files: `git rev-parse --show-toplevel`, `git status --short`, `ls -a`.
3. Make sure git won't pick up the plaintext. `git ls-files | grep -E '(^|/)\.env'` (or the file's name) must not list it. If it is tracked, its secrets are in the history: tell the user it needs `git rm --cached FILE` and the secrets rotated. If it isn't ignored (`git check-ignore -q FILE` fails), suggest adding it to `.gitignore`; the script won't.
4. If the repo is public (`gh repo view --json visibility`), say so: anyone can try passphrases offline, so it should be four or five random words.
5. Give the user one paste-ready command with the absolute path and no inline comments (zsh runs `#` comments as arguments):

   ```
   cd /abs/path/to/repo && byebye-env FILE
   ```

   It asks for the file (Enter keeps `FILE`), the output name, the passphrase (twice the first time) and whether to commit.
6. When they say it's done, check `git log -1 --stat` shows only the encrypted file. Pushing is up to them.

## Decrypt

```
cd /abs/path/to/repo && byebye-env FILE.enc
```

It asks for the passphrase and the output name, and asks before overwriting a file that differs.

Without the script: `openssl enc -d -aes-256-cbc -pbkdf2 -iter 600000 -md sha256 -in FILE.enc | tail -n +2 > FILE`.

`.env.age` files from byebye-env v0.3.0 and earlier are age files: `age -d .env.age > .env`.
