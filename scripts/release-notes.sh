#!/usr/bin/env bash
# Writes a tagged release's notes (Markdown) to stdout, for CI's release job
# (gh release create --notes-file). They say which image the tag is and how
# to run it, then list the commits since the previous tag: every change goes
# straight to master, so GitHub's generated notes (pull requests only) would
# show just Dependabot's.
# Usage: scripts/release-notes.sh TAG   (needs the history and tags: fetch-depth 0)
set -euo pipefail
cd "$(dirname "$0")/.."

tag="${1:?usage: scripts/release-notes.sh TAG}"
# A shallow clone has no earlier tag to find, and would call any release
# the first.
if [ "$(git rev-parse --is-shallow-repository)" = true ]; then
  echo "release-notes: shallow clone; the notes need the whole history (fetch-depth: 0)" >&2
  exit 1
fi
repo="${GITHUB_REPOSITORY:-sunny-azu-red/pitbox-app}"
image="ghcr.io/${repo%%/*}/pitbox"
version="${tag#v}"
sha="$(git rev-parse --short "${tag}^{commit}")"
prev="$(git describe --tags --abbrev=0 --match 'v*' "${tag}^" 2>/dev/null || true)"

cat <<EOF
## Docker image

\`${image}:${version}\`, built from ${sha} for this tag and scanned (its version reads ${tag}), and \`${image}:${version%.*}\`, which follows the newest ${version%.*}.x. To stay on it, set \`PITBOX_TAG=${version}\` in the stack; \`latest\` moves on with \`master\`.

Starting it applies any new migrations to its schema: take a backup first, and read [Upgrades](https://github.com/${repo}/blob/${tag}/docs/deployment.md#upgrades) for what this version moves over.

## Binaries

\`pitbox-${tag}-linux-amd64\` and \`pitbox-${tag}-linux-arm64\` are static builds for running without Docker ([deployment.md](https://github.com/${repo}/blob/${tag}/docs/deployment.md)); photos need \`libvips-tools\` on the machine. \`SHA256SUMS\` lists their checksums.

EOF

if [ -z "$prev" ]; then
  echo "## Changes"
  echo
  echo "The first tagged release: everything up to ${sha} ([history](https://github.com/${repo}/commits/${tag}))."
else
  echo "## Changes since ${prev}"
  echo
  git log --no-merges --reverse --format='- %s (%h)' "${prev}..${tag}"
  echo
  echo "Full diff: [${prev}...${tag}](https://github.com/${repo}/compare/${prev}...${tag})"
fi
