#!/usr/bin/env bash
# The refusals `./build.sh --publish` runs BEFORE it builds anything (/pending 505).
#
# Usage: build/publish-preflight.sh <version>     (from the repository root; non-zero = refuse)
#
# `--publish` pushes the current branch, tags it `v<version>` remotely and uploads binaries built
# from the WORKING TREE. With nothing checking, a release could carry uncommitted edits — binaries
# nobody can rebuild from the tag they are attached to — or a version string the tagged commit's
# own VERSION file does not carry, which is the number every running Nib's update check compares
# against. Both are refused here. What `--publish` publishes is unchanged.
#
# It checks, and does not fix: it never stages, commits, stashes or cleans anything.
#
# An IGNORED file the build would read is refused too (/pending 522): `go build` and the embed read
# the directory, not the index, so a `.go` file held out by `.gitignore` or `.git/info/exclude` is
# compiled into the published binary and is in no clone of the tag. A file under a directory the go
# tool skips (a name starting `.` or `_`, or `testdata`) is not a build input and is left alone —
# except under web/, which is embedded whole (`//go:embed all:web`).
# `TestThePublishPreflightRefuses` drives each refusal.
#
# It also refuses a publish this machine cannot finish (/pending 670) — no nfpm, no gh, or gh signed
# out — and one that would replace the binaries of a release whose tag names another commit
# (/pending 777). Those two ask the machine and the remote; everything above asks only the tree.
set -euo pipefail

refuse() { echo "publish refused: $*" >&2; exit 1; }

want="${1:-}"
[ -n "$want" ] || refuse "no version given"
git rev-parse --is-inside-work-tree >/dev/null 2>&1 || refuse "not inside a git work tree, so nothing ties the binaries to a commit"

# Tracked files, staged or not, must match HEAD: the binaries are built from the working tree.
if ! git diff --quiet HEAD --; then
  refuse "tracked files differ from HEAD ($(git diff --name-only HEAD -- | head -5 | tr '\n' ' ')) — the binaries would be built from code the tag does not point at. Commit or set the change aside first."
fi

# What `//go:embed` reads, from the directives themselves (/pending 1005): an ignored `.bcmap` beside
# `internal/cmapres/cmapres.go`'s `bcmap/*.bcmap` ships as surely as an ignored `.go` file. Each
# pattern is taken relative to its file's directory (`all:` dropped); a test file's embed is not a
# build input.
embeds=()
set -f
while IFS= read -r line; do
  file="${line%%:*}"
  rest="${line#*:}"
  rest="${rest#*:}"
  rest="${rest#//go:embed}"
  dir=""
  case "$file" in */*) dir="${file%/*}/" ;; esac
  for pat in $rest; do
    embeds+=("$dir${pat#all:}")
  done
done < <(git grep -n --full-name -e '^//go:embed' -- '*.go' ':(exclude)*_test.go' || true)
set +f

# Untracked source that `go build` or the embedded web assets would pick up. Not every untracked
# file: a scratch note in the root changes nothing the build reads.
stray="$(git ls-files --others --exclude-standard -- '*.go' 'go.mod' 'go.sum' 'web/' 'build/nfpm.yaml' "${embeds[@]}" | head -5)"
[ -z "$stray" ] || refuse "untracked files the build would read: $(printf '%s' "$stray" | tr '\n' ' ')— commit or remove them first."

# The same files when git is told to IGNORE them: ignoring a file hides it from git, not from the
# compiler. Paths the go tool itself skips are not build inputs.
hidden=""
while IFS= read -r f; do
  case "$f" in
    web/*) ;; # embedded with `all:`, so a dot or underscore name under web/ ships too
    *) case "/$f" in */.*|*/_*|*/testdata/*) continue ;; esac ;;
  esac
  hidden="$hidden$f "
done < <(git ls-files --others --ignored --exclude-standard -- '*.go' 'go.mod' 'go.sum' 'web/' 'build/nfpm.yaml' "${embeds[@]}")
[ -z "$hidden" ] || refuse "ignored files the build would read: $(printf '%s' "$hidden" | cut -d' ' -f1-5) — git ignores them (.gitignore or .git/info/exclude) and the compiler does not, so the release would hold code no clone of its tag has. Track them or move them out of the tree first."

# The version being published is the one the tagged commit carries.
head_version="$(git show HEAD:VERSION 2>/dev/null | tr -d '[:space:]')" || true
[ -n "$head_version" ] || refuse "HEAD has no VERSION file"
[ "$head_version" = "$want" ] || refuse "publishing $want but HEAD's VERSION is $head_version — the tag would name a release its own commit does not claim to be."

# The tools the publish needs, asked for before anything is built or pushed. Without nfpm the
# release carries no .deb, and every dpkg-installed Nib is then offered an update it has no file
# for; with gh missing or signed out the branch is pushed and no release is made.
command -v nfpm >/dev/null 2>&1 || refuse "nfpm not found, so the release would carry no .deb. Install: go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.46.3"
command -v gh >/dev/null 2>&1 || refuse "gh (GitHub CLI) not found, so the branch would be pushed and no release made."
gh auth status >/dev/null 2>&1 || refuse "gh is not signed in (gh auth status), so the branch would be pushed and no release made."

# A release that already exists is re-published with its binaries replaced, so its tag must name
# the commit they are built from. The peeled line (^{}) sorts last and is an annotated tag's commit.
tagged="$(git ls-remote --tags origin "refs/tags/v$want" "refs/tags/v$want^{}" 2>/dev/null)" \
  || refuse "could not ask origin whether v$want is already tagged."
tagged="$(printf '%s\n' "$tagged" | tail -n 1 | cut -f1)"
head_commit="$(git rev-parse HEAD)"
[ -z "$tagged" ] || [ "$tagged" = "$head_commit" ] || refuse "v$want already exists on origin at ${tagged:0:12} and HEAD is ${head_commit:0:12} — its binaries would be replaced by a build of another commit. Bump VERSION, or publish from the tagged commit."

echo "publish preflight: tree matches HEAD, HEAD's VERSION is $want, and nfpm and gh are ready"
