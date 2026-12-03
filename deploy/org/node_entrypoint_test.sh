#!/usr/bin/env bash
# Exercises scripts/node-entrypoint.sh offline: with a GitHub token, git must end up able to fetch a
# credential for github.com through the gh that ships in the image (gh 2.23.0 has no `setup-git --force`),
# and a broken setup must stop the container instead of letting a private clone fail later.
set -eu
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/bin" "$work/home"
# The entrypoint sources drop-root.sh from the image path; point it at the repository copy.
sed "s#/opt/org/drop-root.sh#$PWD/scripts/drop-root.sh#" scripts/node-entrypoint.sh >"$work/entry.sh"
chmod +x "$work/entry.sh"

# A stand-in for gh 2.23.0: no --force flag; setup-git writes gh as git's helper; git-credential answers
# with the token. FAKE_GH_SETUP_FAILS makes setup-git fail the way a gh that cannot sign in does.
cat >"$work/bin/gh" <<'FAKE'
#!/usr/bin/env bash
case "$1 $2" in
  "auth setup-git")
    for a in "$@"; do [ "$a" != "--force" ] || { echo "unknown flag: --force" >&2; exit 1; }; done
    [ -z "${FAKE_GH_SETUP_FAILS:-}" ] || { echo "not logged in" >&2; exit 1; }
    git config --global credential.https://github.com.helper "!$0 auth git-credential" ;;
  "auth git-credential")
    [ "$3" = get ] && printf 'protocol=https\nhost=github.com\nusername=x-access-token\npassword=%s\n' "$GH_TOKEN" ;;
  *) exit 64 ;;
esac
FAKE
chmod +x "$work/bin/gh"

failed=0
row() {
  local name=$1
  shift
  if "$@"; then printf 'PASS: %s\n' "$name"; else printf 'FAIL: %s\n' "$name"; failed=1; fi
}
run() { env -i PATH="$work/bin:$PATH" HOME="$work/home" GH_TOKEN=tok-123 "$@" "$work/entry.sh" \
  sh -c 'printf "protocol=https\nhost=github.com\n\n" | git credential fill'; }

out=$(run 2>&1 || true)
row "git gets the token for github.com from gh" grep -q '^password=tok-123$' <<<"$out"

rm -rf "$work/home" && mkdir -p "$work/home"
status=0
out=$(run FAKE_GH_SETUP_FAILS=1 2>&1) || status=$?
row "a failed gh setup-git stops the container" test "$status" -ne 0
row "a failed gh setup-git says why" grep -qi 'setup-git' <<<"$out"

exit "$failed"
