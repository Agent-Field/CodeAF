#!/bin/sh
# Entrypoint of the reasoner images (swe-af, pr-af). Two jobs, then the node:
#   1. a node that is sent a key as a mounted file or a platform variable never
#      has it baked into the image; a *_FILE variable is read into the plain one;
#   2. git is told who it is and to sign in with the GitHub token when there is one.
set -eu
ORG_UID="${ORG_UID:-10002}" ORG_HOME="${ORG_HOME:-/home/sweaf}" ORG_DIRS="${ORG_DIRS:-/workspaces}" . /opt/org/drop-root.sh

for name in AGENTFIELD_API_KEY OPENROUTER_API_KEY GH_TOKEN; do
  eval "file=\${${name}_FILE:-}"
  if [ -n "$file" ] && [ -r "$file" ]; then
    eval "export ${name}=\$(cat \"\$file\")"
  fi
done

git config --global user.name "${GIT_AUTHOR_NAME:-codeaf org}"
git config --global user.email "${GIT_AUTHOR_EMAIL:-codeaf-org@users.noreply.github.com}"
# gh in the image (Debian's 2.23) has no `setup-git --force`; with GH_TOKEN set it needs none. Without a
# working helper SWE-AF cannot clone a private repository, so a failed setup stops the container here.
if [ -n "${GH_TOKEN:-}" ]; then
  if ! command -v gh >/dev/null 2>&1; then
    echo "node-entrypoint: GH_TOKEN is set but gh is missing; git cannot sign in to github.com" >&2
    exit 1
  fi
  if ! err=$(gh auth setup-git --hostname github.com 2>&1); then
    echo "node-entrypoint: gh auth setup-git failed: $err" >&2
    exit 1
  fi
  if ! printf 'protocol=https\nhost=github.com\n\n' | GIT_TERMINAL_PROMPT=0 git credential fill 2>/dev/null | grep -q '^password=.'; then
    echo "node-entrypoint: after gh auth setup-git, git still has no credential for github.com" >&2
    exit 1
  fi
fi

# The keyless smoke test needs a repository for SWE-AF to plan against, on THIS container's disk
# (the runner that creates the job is another container). Only when asked to, and only once.
if [ -n "${SMOKE_FIXTURE_REPO:-}" ] && [ ! -d "$SMOKE_FIXTURE_REPO/.git" ]; then
  mkdir -p "$SMOKE_FIXTURE_REPO" \
    && printf '# smoke fixture\n' > "$SMOKE_FIXTURE_REPO/README.md" \
    && git -C "$SMOKE_FIXTURE_REPO" init -q -b main \
    && git -C "$SMOKE_FIXTURE_REPO" add README.md \
    && git -C "$SMOKE_FIXTURE_REPO" commit -q -m "fixture"
fi

exec "$@"
