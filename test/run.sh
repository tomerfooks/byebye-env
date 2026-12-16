#!/usr/bin/env bash
# End-to-end tests: drives the real prompts through expect. Needs bash, openssl, git and expect.
set -uo pipefail
root=$(cd "$(dirname "$0")/.." && pwd); bin=$root/byebye-env; drive=$root/test/drive.exp
P="correct horse battery"; fails=0
w=$(mktemp -d); trap 'rm -rf "$w"' EXIT; cd "$w" || exit 1
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t
run(){ expect "$drive" "$bin" "$@" > out.log 2>&1; }   # run [ARG] -- ANSWERS...
ok(){ echo "ok   $1"; }
bad(){ echo "FAIL $1"; sed 's/^/     | /' out.log 2>/dev/null; fails=$((fails+1)); }
check(){ local name=$1; shift; if "$@"; then ok "$name"; else bad "$name"; fi; }
has(){ tr -d '\r' < out.log | grep -q -- "$1"; }

printf '# db\nexport DB_URL="postgres://u:p@h/db"\nTOKEN=abc # note\n\n' > .env; cp .env env.orig
printf '{"key": "s3cret",\n "list": [1, 2]}' > keys.json; cp keys.json keys.orig
head -c 4096 /dev/urandom > blob.bin; cp blob.bin blob.orig

run -- "" "" short123;                          check "refuses a passphrase under 12 characters" has "at least 12"
run -- "" "" "$P" "$P x";                        check "refuses differing passphrases" has "passphrases differ"
check "nothing written after a refusal" test ! -e .env.enc
run -- "" "" "$P" "$P";                          check "packs .env into .env.enc by default" has "packed .env -> .env.enc"
check "output is an openssl salted file" test "$(head -c 8 .env.enc)" = Salted__
check "plain openssl opens it" sh -c "openssl enc -d -aes-256-cbc -pbkdf2 -iter 600000 -md sha256 -pass pass:'$P' < .env.enc | head -1 | grep -qx 'BENV1 .env'"
cp .env.enc first.enc
run -- "" "" "$P";                               check "repacking an unchanged file keeps the output" has ".env unchanged"
check "output bytes untouched" cmp -s .env.enc first.enc
run -- "" "" "wrong passphrase!";                check "repacking with another passphrase is refused" has "wrong passphrase"
run keys.json -- "" vault.bin "$P" "$P";         check "packs any file under a chosen name" has "packed keys.json -> vault.bin"
run -- blob.bin "" "$P" "$P";                    check "packs binary data" test -s blob.bin.enc
rm .env keys.json blob.bin
run -- "" "wrong passphrase!";                   check "wrong passphrase on unpack" has "wrong passphrase for .env.enc"
check "no file written for a wrong passphrase" test ! -e .env
run -- "" "$P" "";                               check "default input falls back to .env.enc" has "unpacked .env.enc -> .env"
check ".env restored byte for byte" cmp -s .env env.orig
check "restored with mode 600" test -z "$(find .env -perm -o=r -o -perm -g=r)"
run -- vault.bin "$P" "";                        check "default output is the original name" has "unpacked vault.bin -> keys.json"
check "json restored byte for byte" cmp -s keys.json keys.orig
run -- blob.bin.enc "$P" "";                     check "binary restored byte for byte" cmp -s blob.bin blob.orig
run -- vault.bin "$P" "";                        check "identical output is left alone" has "already up to date"
echo changed > keys.json
run -- vault.bin "$P" "" n;                      check "declining overwrite keeps the file" grep -qx changed keys.json
run -- vault.bin "$P" "" y;                      check "accepting overwrite restores it" cmp -s keys.json keys.orig
printf 'not encrypted' > plain.txt
run -- .env plain.txt "$P";                      check "refuses to overwrite a non-byebye-env file" has "not a byebye-env file"
check "help works" sh -c "'$bin' --help | grep -q 'usage: byebye-env'"

# git: commit offers the encrypted file alone, never pushes
git init -q --bare remote.git; git clone -q remote.git repo 2>/dev/null; cd repo || exit 1
git commit -q --allow-empty -m init; git push -q origin HEAD 2>/dev/null
printf 'A=1\n' > .env; echo other > other.txt; git add other.txt
run -- "" "" "$P" "$P" n;                        check "declining commit makes no commit" test "$(git rev-list --count HEAD)" = 1
run -- "" "" "$P" y;                             check "unchanged but uncommitted output is still offered" has "committed .env.enc (not pushed)"
check "commit holds only the encrypted file" test "$(git show --name-only --format= HEAD)" = .env.enc
check "other staged changes stay staged" test "$(git diff --cached --name-only)" = other.txt
check "plaintext not committed" sh -c '! git ls-files | grep -qx .env'
check "nothing pushed" test "$(git rev-parse HEAD~1)" = "$(git --git-dir=../remote.git rev-parse HEAD)"
run -- "" "" "$P";                               check "no commit question when nothing changed" sh -c "! tr -d '\r' < out.log | grep -q Commit"
git add .env 2>/dev/null; git commit -qm leak; printf 'A=2\n' > .env
run -- "" "" "$P" n;                             check "warns when git tracks the plaintext" has "already in the history"

echo
if [ "$fails" = 0 ]; then echo "all tests passed"; else echo "$fails failed"; exit 1; fi
