#!/usr/bin/env bash
# The maths carve-out's corpus instrument (PLAN-pdf-maths P02.S01 T02; D10's recall pin, grill pin A4, P03.S01's
# hostile-sources pin): on real TeX papers, how many formulas does nib's carve-out find whole, and how many regions does
# it draw that hold no formula?
#
# Not a tier and not a gate, like build/accuracy.sh and build/exportfidelity.sh, and for their reason: the sources are
# other people's, so the corpus is a LOCAL list that is never committed:
#
#     ~/nib/math-corpus.txt        (or NIB_MATHCORPUS_LIST=/some/list.txt)
#
# NIB_MATHCORPUS_DUMP=<dir> also writes <dir>/<id>.tsv per scored source: every formula not found whole or start-only
# (`formula`, its outcome, page, kind, TeX) and every false region (`region`, page, box, text) — the instrument for
# classing what the carve-out misses (/pending 1012, ADR-236). It changes no score.
#
# Its source lines are `arxiv:<id> sha256=<hex> licence=<id>` (the origin is named in the line: an arXiv e-print,
# fetched from https://arxiv.org/src/<id>), or `file:<path> sha256=<hex> licence=<id>` for a local source (the committed
# fixture's validation). P01's `<pdf>\t<pages>` lines in the same list are left to their own readers.
#
# Fetching: one file per source into $NIB_MATHCORPUS_DIR/src (default ~/nib/maths-corpus/arxiv, refused inside the
# repository), at least 3 s between requests, a generic User-Agent, and **a file whose SHA-256 is not the list's is
# REFUSED, never scored** (build/producers-fetch.sh's rule): it is not written, and a copy already there that still
# matches is kept. A source already present and matching is not fetched again.
#
# Building (in TestMathCorpus, internal/pdfops/mathcorpus_test.go), under the hostile-sources pin BY NAME: each source
# is unpacked into its own temporary directory; single-.tex sources only (pandoc --sandbox cannot follow \input — a
# multi-file source is refused and counted); `openin_any=p openout_any=p shell_escape=f`, `ulimit -f`, `timeout 120
# pdflatex -no-shell-escape -interaction=nonstopmode -halt-on-error -synctex=1 -output-directory=<outside>`; `timeout 60
# pandoc --sandbox +RTS -M512m -RTS -f latex -t json` on stdin; the built PDF is written to a temporary name and renamed;
# one result row per document, keyed by source hash, nib and tool versions, so a rerun resumes. Every tool call has a
# timeout and a build gets its own empty TEXMFVAR, so a font one build generates is never read by the next.
#
# The nib in the key is VERSION, HEAD, and a digest of the tree's change against HEAD in the package directories the two
# scoring tests build from (`go list -deps -test`), go.mod, go.sum and third_party/ (tracked diff, then each untracked file's name and content); a git that fails is NOT RUN, never an empty
# change. A row is written only for a result the source's bytes decide: a source that was not there (a failed fetch),
# not the pinned bytes, or whose tools answered an error is looked at again next run. Declared: a build or pandoc run
# killed by its timeout is not told apart from one that failed, so it is resumed as build-failed/pandoc-failed; delete
# its row in $NIB_MATHCORPUS_DIR/results.tsv to retry.
#
# It prints COUNTS and arXiv identifiers only, and every cause a check fails for (the test's own error lines). The
# verdict line is `MATHCORPUS verdict=go|no-go|insufficient|NOT-RUN`. Exit status: 0 go; 3 NOT RUN (a tool, the list,
# the TeX tree or the validator missing, named); 1 everything else — no-go, the third verdict, a fetch that failed or
# was refused, an EPUB with an error. The third verdict, `insufficient`, is any of: fewer than 300 located formulas;
# more than 5% of the scanned formulas in excluded documents; more than 10% of the listed DOCUMENTS excluded (a document
# refused before its scan weighs no formula — the list is curated to sources that align here, so below ten sources this
# means none); more than 10% of the scored documents' formulas unlocated; more than 10% of the regions unjudged.
#
# The parser's measurement (D10, ADR-233) prints its own line, `MATHCORPUS parser verdict=go|no-go|insufficient`, and
# decides the exit status with the carve-out's: anything but go on either is 1. Two inputs select what it reads.
# NIB_MATHCORPUS_LABELS names the labels file (default $NIB_MATHCORPUS_DIR/labels.jsonl). NIB_MATHCORPUS_REGIONS names
# hand-written regions for a validation run of the alignment; such a run carries no parse, prints `MATHCORPUS parser
# NOT RUN`, and exits 3 rather than letting the carve-out's verdict stand for a measurement nobody took.
#
# What this harness CANNOT discharge
#   - A formula with no maths-face glyph (G6), a seedless one, is a miss here like any other; the instrument does not
#     say why a formula was missed.
#   - The location is SyncTeX's: an inline formula is two points (its math-on and math-off nodes), not
#     its ink. A display is its INK: the pdftotext -bbox words inside SyncTeX's box for its lines, number
#     included, less any word `synctex edit` sends to a line before the display's first, and it is whole only when
#     one region spans all of them and reaches no other word. Declared: the paragraph line TeX packs when it reads
#     the display's opening is still ink where SyncTeX tags its words with the display's OWN first line (measured,
#     wave B: "then", "relation", "candidate:", "as:" all edit to the display's line, so the before-line rule took 1
#     display of the ~6 A2 named).
#   - A formula inside a moving argument (\section, \subsection, \caption, \subcaption, \footnote, \thanks,
#     \title, \item[..], the outermost deciding) has its boxes tagged with the line where the argument closed — for
#     the title, \maketitle's — because TeX reads the argument whole. It is located by its pair among that line's
#     math nodes, only where the line holds exactly one pair per formula sharing it; otherwise it is unlocated.
#   - pdftotext reads a Type 3 bitmap text face (EC fonts as PK, where cm-super is not installed) that Nib
#     cannot, so a display numbered in one is a miss here that a machine with cm-super would not set.
#   - A region `synctex edit` sends back inside a scanned formula's window — its own source lines, and for one in a
#     moving argument the argument's closing line — where that formula is unlocated or placed on another page (LaTeX's
#     copy in a running head), or to a bibliography line holding maths, is UNJUDGED: counted apart, out of the false
#     positives' denominator, and its share is gated. A region sent back to a line any formula placed on the region's
#     own page holds in its window, to a line beside a formula or between it and its argument's close, or to a prose
#     line of the bibliography stays a false positive.
#   - An inline formula is whole when one region holds both its points and reaches no word outside its span along its
#     line; a region that grows over another line's word inside the formula's own columns is not seen (a script's
#     word is there too, and SyncTeX gives no inline ink).
#
# The corpus EPUBs (D12's textbook pin, P02.S01 T08). After scoring, each scored source's build is written as an EPUB
# through the model (internal/docwrite/epub's TestMathCorpusEpubs, into $NIB_MATHCORPUS_DIR/epub) and checked by EPUBCheck
# through wtest's one argument spelling: `java -jar $NIB_EPUBCHECK_JAR`, else `epubcheck` on PATH. Every EPUB must be
# RUN with 0 errors; the validator's version and the measured timeout are printed (`MATHCORPUS epubcheck RUN …`). No
# validator prints `MATHCORPUS epubcheck verdict=NOT-RUN <why>` and the script exits non-zero, as for a timeout.
#
# The TeX tree (build pin A7). The machine's TeX Live 2023 has neither cm-super nor the lmodern package, so an EC text
# face came out as Type 3 bitmap fonts Nib cannot read (45 equation numbers on 2506.05492); nor REVTeX, the class most
# two-column physics papers use, which the corpus needs to see a gutter (code review 2026-12-08, K1). The corpus builds
# with a tree of the instrument's OWN, never a system change: TeX Live 2023's final archives of these packages (and of
# soul, listofitems, elsarticle and ulem, without which five of the fifteen held-out sources did not build), each pinned
# below by URL and SHA-256, fetched by `--fetch-tex` into a fresh directory, refused on any other digest, and unpacked
# into a fresh $NIB_MATHCORPUS_TEXMF (default ~/.cache/pdf2epub-eval/texmf). pdflatex reaches it ONLY through the
# environment of each build (TEXMFHOME = the tree, TEXMFVAR beside it, so nothing is written to ~/texmf or
# ~/.texlive*), and its map files are added by `\pdfmapfile{+…}` ahead of the source — no updmap. A missing tree is
# NOT RUN, named, before anything is fetched or built. The tree's `.nib-texmf` (the archives' digests) is part of each
# result row's key, so a rebuilt tree rebuilds every source.
#
# Usage: ./build/mathcorpus.sh            score the list
#        ./build/mathcorpus.sh --fetch-tex  make the TeX tree (once), then stop
set -uo pipefail
cd "$(dirname "$0")/.."
repo=$(pwd -P)

# name, URL, SHA-256, bytes: TeX Live 2023's final archives (tlnet-final), the release the machine's pdfTeX is.
TEX_PINS=(
	"cm-super https://ftp.math.utah.edu/pub/tex/historic/systems/texlive/2023/tlnet-final/archive/cm-super.tar.xz 70867904e38451ab1a11ba4677dd5891914f128170b53fac26d3e9dca9d326e4 64562404"
	"lm https://ftp.math.utah.edu/pub/tex/historic/systems/texlive/2023/tlnet-final/archive/lm.tar.xz edc2b597c0b9c70ed6d18ca12778dde3dee59396c1e2ec983beea9c34099519c 11944816"
	"revtex https://ftp.math.utah.edu/pub/tex/historic/systems/texlive/2023/tlnet-final/archive/revtex.tar.xz d25056f590995ebfe95edf1ee16057cbe8e091dec4ce9fb5aa6579c42d4adb8d 67824"
	"soul https://ftp.math.utah.edu/pub/tex/historic/systems/texlive/2023/tlnet-final/archive/soul.tar.xz d5bdc439d8e316682d433f0610063953eed6fbdf3263974081e919dd8902c082 8944"
	"listofitems https://ftp.math.utah.edu/pub/tex/historic/systems/texlive/2023/tlnet-final/archive/listofitems.tar.xz d8595677502817b4c1ee76f4c0cc2ef040903a12759a1a50053beea82af289cb 7752"
	"elsarticle https://ftp.math.utah.edu/pub/tex/historic/systems/texlive/2023/tlnet-final/archive/elsarticle.tar.xz 7b6deee92f8c089378dfdb6121f1cb0e3c301a8bd8506034529039848baa54a5 18868"
	"ulem https://ftp.math.utah.edu/pub/tex/historic/systems/texlive/2023/tlnet-final/archive/ulem.tar.xz cb1af29d7f2c9d9c08f8f5b065b3a78b0ffe25b32f8e2a833408c25e8b7b29d5 6512"
)
TEXMF="${NIB_MATHCORPUS_TEXMF:-$HOME/.cache/pdf2epub-eval/texmf}"
# The files a build needs from the tree; texTreeFiles in mathcorpus_test.go names the same.
TEX_NEEDS=(.nib-texmf tex/latex/lm/lmodern.sty fonts/map/dvips/lm/lm.map fonts/map/dvips/cm-super/cm-super-t1.map fonts/map/dvips/cm-super/cm-super-ts1.map tex/latex/revtex/revtex4-2.cls
	tex/generic/soul/soul.sty tex/generic/listofitems/listofitems.sty tex/latex/elsarticle/elsarticle.cls tex/generic/ulem/ulem.sty)

if [ "${1:-}" = "--fetch-tex" ]; then
	if [ -e "$TEXMF" ]; then
		echo "MATHCORPUS tex: $TEXMF already exists; remove it by hand to make it again" >&2
		exit 1
	fi
	command -v curl >/dev/null || { echo "MATHCORPUS tex: missing curl" >&2; exit 3; }
	mkdir -p "$(dirname "$TEXMF")"
	dl=$(mktemp -d "$(dirname "$TEXMF")/texmf-dl.XXXXXX") || exit 1
	stage=$(mktemp -d "$(dirname "$TEXMF")/texmf-stage.XXXXXX") || exit 1
	# A failure leaves neither directory behind; a tree that was made keeps its downloads.
	made=0
	trap '[ "$made" = 1 ] || rm -rf "$dl" "$stage"' EXIT
	for pin in "${TEX_PINS[@]}"; do
		read -r name url sha size <<<"$pin"
		curl -sSfL --max-time 900 --max-filesize "$size" -A 'texfetch/1' -o "$dl/$name.tar.xz" "$url" || { echo "MATHCORPUS tex: could not fetch $name" >&2; exit 1; }
		got_size=$(stat -c %s "$dl/$name.tar.xz")
		if [ "$got_size" != "$size" ]; then
			echo "MATHCORPUS tex: REFUSED $name: $got_size bytes, pinned $size; nothing unpacked" >&2
			exit 1
		fi
		got=$(sha256sum "$dl/$name.tar.xz" | cut -c1-64)
		if [ "$got" != "$sha" ]; then
			echo "MATHCORPUS tex: REFUSED $name: SHA-256 $got, pinned $sha; nothing unpacked" >&2
			exit 1
		fi
		# Regular files and directories only, relative, no "..": anything else refuses the tree.
		if tar -tvJf "$dl/$name.tar.xz" | grep -qv '^[-d]' || tar -tJf "$dl/$name.tar.xz" | grep -qE '^/|(^|/)\.\.(/|$)'; then
			echo "MATHCORPUS tex: REFUSED $name: an entry that is not a plain relative file" >&2
			exit 1
		fi
		tar -xJf "$dl/$name.tar.xz" -C "$stage" --no-same-owner --exclude='tlpkg/*' || exit 1
		echo "$name $sha $size" >>"$stage/.nib-texmf"
	done
	mv "$stage" "$TEXMF" || exit 1
	made=1
	echo "MATHCORPUS tex: made $TEXMF (downloads kept in $dl)"
	exit 0
fi

LIST="${NIB_MATHCORPUS_LIST:-$HOME/nib/math-corpus.txt}"
if [ ! -f "$LIST" ]; then
	echo "MATHCORPUS verdict=NOT-RUN no list at $LIST (a local list of sources; see this script's header)"
	exit 3
fi
DIR="${NIB_MATHCORPUS_DIR:-$HOME/nib/maths-corpus/arxiv}"
mkdir -p "$DIR/src"
DIR=$(cd "$DIR" && pwd -P)
case "$DIR/" in "$repo"/*)
	echo "MATHCORPUS verdict=NOT-RUN refusing a corpus directory inside the repository ($DIR) — it is never committed"
	exit 3
	;;
esac

# The TeX tree, before any tool or fetch: without it the EC text face is a bitmap font and lmodern is not there.
for f in "${TEX_NEEDS[@]}"; do
	if [ ! -f "$TEXMF/$f" ]; then
		echo "MATHCORPUS verdict=NOT-RUN no TeX tree at $TEXMF ($f is missing; make it with ./build/mathcorpus.sh --fetch-tex)"
		exit 3
	fi
done
TEXMF=$(cd "$TEXMF" && pwd -P)

# Tools, by name (D10's tools-by-name pin). pandoc may sit off PATH: NIB_PANDOC names it.
PANDOC="${NIB_PANDOC:-$(command -v pandoc || true)}"
missing=()
for t in pdflatex synctex pdftotext go timeout; do command -v "$t" >/dev/null || missing+=("$t"); done
[ -n "$PANDOC" ] && [ -x "$PANDOC" ] || missing+=("pandoc")
if [ "${#missing[@]}" -gt 0 ]; then
	echo "MATHCORPUS verdict=NOT-RUN missing: ${missing[*]}"
	exit 3
fi

fetched=0 kept=0 refused=0 failed=0 last=0
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
while read -r src sha lic _; do
	case "$src" in arxiv:*) ;; *) continue ;; esac
	id=${src#arxiv:} sha=${sha#sha256=}
	if ! [[ "$id" =~ ^[0-9]{4}\.[0-9]{4,5}(v[0-9]+)?$ ]] || ! [[ "$sha" =~ ^[0-9a-f]{64}$ ]] || [[ "$lic" != licence=* ]]; then
		echo "MATHCORPUS line not understood: $src" >&2
		failed=$((failed + 1))
		continue
	fi
	f="$DIR/src/$id.src"
	if [ -f "$f" ] && [ "$(sha256sum "$f" | cut -c1-64)" = "$sha" ]; then
		kept=$((kept + 1))
		continue
	fi
	command -v curl >/dev/null || { echo "MATHCORPUS verdict=NOT-RUN missing: curl (to fetch $id)"; exit 3; }
	now=$(date +%s)
	[ $((now - last)) -lt 3 ] && sleep $((3 - (now - last)))
	last=$(date +%s)
	if ! curl -sSfL --max-time 120 --max-filesize 268435456 -A 'mathcorpus-fetch/1' -o "$work/$id" "https://arxiv.org/src/$id" 2>"$work/curl.err"; then
		echo "MATHCORPUS MISSING $id: $(tr -d '\n' <"$work/curl.err")" >&2
		failed=$((failed + 1))
		continue
	fi
	got=$(sha256sum "$work/$id" | cut -c1-64)
	if [ "$got" != "$sha" ]; then
		echo "MATHCORPUS REFUSED $id: SHA-256 $got, the list pins $sha; not written" >&2
		refused=$((refused + 1))
		continue
	fi
	mv "$work/$id" "$f.tmp" && mv "$f.tmp" "$f"
	fetched=$((fetched + 1))
done < <(tr -d '\r' <"$LIST")
echo "MATHCORPUS fetch: fetched=$fetched kept=$kept refused=$refused failed=$failed"

# The row key names the nib that scored it: the version, HEAD, and the tree's change against HEAD under everything the
# scoring compiles — every directory of this module the two scoring packages and their tests depend on, ASKED of
# `go list` (a hand list left mdpdf/ out, whose widths the carve-out reads), plus go.mod, go.sum and third_party/ — each
# untracked file by its name and content (NUL-separated, so a name with a space is one name). A git or a go list that
# fails is NOT RUN: an empty change would resume another tree's rows.
mod=$(go list -m 2>"$work/git.err") &&
	mapfile -t pkgdirs < <(go list -deps -test -f '{{if .Module}}{{if eq .Module.Path "'"$mod"'"}}{{.Dir}}{{end}}{{end}}' ./internal/pdfops/ ./internal/docwrite/epub/ 2>>"$work/git.err" | sort -u | sed "s#^$PWD/##") &&
	[ "${#pkgdirs[@]}" -gt 1 ] ||
	{ echo "MATHCORPUS verdict=NOT-RUN go list could not name the packages scored: $(tr '\n' ' ' <"$work/git.err")"; exit 3; }
keyed=("${pkgdirs[@]}" go.mod go.sum third_party)
head=$(git rev-parse HEAD 2>"$work/git.err") &&
	diff=$(git diff HEAD -- "${keyed[@]}" 2>>"$work/git.err" | sha256sum | cut -c1-64) &&
	untracked=$(git ls-files -z --others --exclude-standard -- "${keyed[@]}" 2>>"$work/git.err" | sort -z | xargs -0 -r sha256sum -- | sha256sum | cut -c1-64) ||
	{ echo "MATHCORPUS verdict=NOT-RUN git could not name the tree: $(tr '\n' ' ' <"$work/git.err")"; exit 3; }
nibkey="$(cat VERSION 2>/dev/null || echo dev)+${head:0:12}+$(printf '%s %s' "$diff" "$untracked" | sha256sum | cut -c1-12)"

# Each test's own lines are kept: MATHCORPUS counts, the verdicts, and the indented error lines that say why a check
# failed (t.Errorf), which a filter on MATHCORPUS alone would drop.
keep='^(MATHCORPUS|--- (FAIL|SKIP)|FAIL|ok|panic|    )'
# A previous run's EPUB inputs are never checked again: a scoring that stops before writing its own leaves none.
rm -f "$DIR/epub-inputs.tsv"
NIB_MATHCORPUS_LIST="$LIST" NIB_MATHCORPUS_DIR="$DIR" NIB_PANDOC="$PANDOC" NIB_MATHCORPUS_NIB="$nibkey" NIB_MATHCORPUS_TEXMF="$TEXMF" \
	go test ./internal/pdfops/ -run '^TestMathCorpus$' -count=1 -timeout 6h -v 2>&1 | tee "$work/score.log" | grep --line-buffered -E "$keep"
status=${PIPESTATUS[0]}
grep -q '^MATHCORPUS verdict=NOT-RUN' "$work/score.log" && status=3
# A run that scored the carve-out but not the parser measured half of what this instrument is for.
grep -q '^MATHCORPUS parser NOT RUN' "$work/score.log" && [ "$status" -eq 0 ] && status=3
# A source the list names and this run could not fetch, or refused, is a run that did not measure the list.
[ $((refused + failed)) -gt 0 ] && [ "$status" -eq 0 ] && status=1
# The corpus EPUBs, from the inputs TestMathCorpus wrote (each scored source's build).
if [ -f "$DIR/epub-inputs.tsv" ]; then
	NIB_MATHCORPUS_EPUBS="$DIR/epub-inputs.tsv" NIB_EPUBCHECK_JAR="${NIB_EPUBCHECK_JAR:-}" \
		go test ./internal/docwrite/epub/ -run '^TestMathCorpusEpubs$' -count=1 -timeout 1h -v 2>&1 | tee "$work/epub.log" | grep --line-buffered -E "$keep"
	estatus=${PIPESTATUS[0]}
	grep -q '^MATHCORPUS epubcheck verdict=NOT-RUN' "$work/epub.log" && estatus=3
else
	echo "MATHCORPUS epubcheck verdict=NOT-RUN no EPUB inputs at $DIR/epub-inputs.tsv (the scoring wrote none)"
	estatus=3
fi
[ "$status" -eq 0 ] && status=$estatus
exit "$status"
