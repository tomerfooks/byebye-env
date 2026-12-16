---
name: byebye-env
description: Encrypt a repo's .env with a passphrase and commit the encrypted .env.age, or get it back after cloning, into a file, the shell or one command. Use this whenever the user wants to store, back up, sync, commit or push env files, API keys or secrets in a git repo, says "byebye-env", "encrypt my .env", "push my env to github", "restore the env on this machine", or asks how to get their secrets onto a new machine, even if they don't name the tool.
---

# byebye-env

`byebye-env` keeps `.env` files in git safely. The plaintext stays local and gitignored, and an encrypted copy, `FILE.age`, is committed. `FILE.age` is a standard age file holding the `.env` byte for byte.

The passphrase never passes through you. The binary reads it only from the terminal with echo off and refuses to run without one, so your shell tool cannot run these commands. Don't ask the user for their passphrase, don't put it in a command, and don't try to feed it another way. Your part is preparing the repo, handing the user one command to run in their own terminal, and checking the result afterwards.

Don't read the plaintext env files either. The binary does all the reading.

## Commands

```
byebye-env push [FILE...]          pack, then commit only the .age files and .gitignore, and git push
byebye-env pack [FILE...]          check FILE (default .env) and encrypt it to FILE.age
byebye-env unpack [FILE.age...]    decrypt back to the file (default .env.age); -force overwrites
byebye-env export [FILE.age...]    eval "$(byebye-env export)" loads the variables into the shell
byebye-env run [FILE.age... --] CMD  run CMD with the variables, no file written
```

What the binary already guarantees, so you don't need to check by hand:
- the `.env` must parse before it is encrypted; errors name the line;
- each plaintext file is added to `.gitignore` if git doesn't ignore it yet;
- it refuses a plaintext file that git already tracks;
- `push` commits only the `.age` files and `.gitignore`, even if other changes are staged, and makes no commit when nothing changed;
- the passphrase that opens an existing `.age` is asked once; a new one needs 12 characters and a second entry;
- `unpack` never overwrites a file that differs without `-force`.

## Push the env

1. Make sure the binary exists: `command -v byebye-env`. If it is missing, `go install github.com/tomerfooks/byebye-env@latest`, or a binary from https://github.com/tomerfooks/byebye-env/releases/latest.
2. Look at the repo without opening secret files: `git rev-parse --show-toplevel`, `git remote -v`, `git status --short`, and `ls -a` to see which env files exist. Ask which to include if there is more than `.env` and the user didn't say.
3. Check that no plaintext env file is tracked: `git ls-files | grep -E '(^|/)\.env'`. Anything other than `*.age` and `*.example` means its secrets are in the history: tell the user it needs `git rm --cached FILE` and the secrets inside rotated.
4. If the repo is public (`gh repo view --json visibility`), say so. Anyone can then try passphrases offline, so a long one matters more.
5. Give the user one paste-ready command with the absolute path and no inline comments (zsh runs `#` comments as arguments):

   ```
   cd /abs/path/to/repo && byebye-env push
   ```

   It asks for the passphrase, twice the first time. Recommend four or five random words.
6. When they say it's done, check: `git log -1 --stat` shows only `.age` files and maybe `.gitignore`, and `git ls-files | grep -E '(^|/)\.env'` lists only `.age` files.

## Restore on another machine

After cloning, install the binary if needed, then give the user one of these for their terminal:

```
cd /abs/path/to/repo && byebye-env unpack
cd /abs/path/to/repo && byebye-env run npm start
```

`eval "$(byebye-env export)"` loads the variables into their current shell. If a local `.env` differs, `unpack` stops; let the user decide about `-force`.

Without byebye-env, `age -d .env.age > .env` gives the same file.

## Strength

Guessing the passphrase is the weak point. scrypt makes each guess cost about a second of CPU and 256 MiB of memory. A short PIN falls quickly; four or five random words are out of reach. Old `.age` versions stay in git history and still open with the passphrase that made them, so rotating the secrets themselves is what really retires them.
