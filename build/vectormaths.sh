#!/usr/bin/env bash
# The shape-drawn maths instrument (PLAN-pdf-maths P05.S01, D11): on books that draw their inline maths as path fills
# (Prince with MathJax), how many formulas does the export keep as a picture in their sentence, and how many pictures does
# it cut that hold no formula?
#
# Not a tier and not a gate, like the maths corpus instrument and build/accuracy.sh: the books are other people's, so the list is
# a LOCAL file that is never committed:
#
#     ~/nib/vector-maths-pages.txt     (or NIB_VECTORMATHS_LIST=/some/list.txt)
#
# One PDF path a line (`~/` allowed, `#` comments). The labels are the books' own tags (TestVectorMathsCorpus,
# internal/pdfops/vectormaths_test.go): every formula is a Figure whose /Alt speaks it, and a label is the union box of
# the paths drawn under that Figure's marked content. A label is INLINE when a text run that is no formula's shares its
# line (a list item's number included), DISPLAY otherwise, a PICTURE when its alt describes one.
#
# The verdict line is `VECTORMATHS verdict=go|no-go|insufficient|error`: go is inline recall >= 0.90 with false
# positives <= 5% of the regions (D11's floor, written before the code; a region on a picture's label is false too),
# insufficient fewer than 100 inline labels, error a listed document that could not be measured. Exit status: 0 go;
# 3 NOT RUN (no list, a listed PDF missing, or an output directory inside the repository); 1 anything else. It prints
# counts and file names only; the labels are written to $NIB_VECTORMATHS_OUT/labels.tsv (default ~/nib/vector-maths),
# and a seeded sample of 40 inline labels to sample.tsv there, for a reader to check against the page.
#
# What this harness CANNOT discharge
#   - Labels are only as good as the book's tags: a formula Prince tagged as something else is no label, and a region
#     on it is a false positive here. sample.tsv's 40 are checked against the drawn page by a reader (P05.S01 did).
#   - Display maths drawn as shapes is counted and reported, never judged: D11 is maths inside a line.
#   - A book whose maths is drawn as shapes and not tagged has no labels and cannot be scored.
set -euo pipefail
cd "$(dirname "$0")/.."
LIST="${NIB_VECTORMATHS_LIST:-$HOME/nib/vector-maths-pages.txt}"
OUT="${NIB_VECTORMATHS_OUT:-$HOME/nib/vector-maths}"
if [ ! -f "$LIST" ]; then
	echo "VECTORMATHS verdict=NOT-RUN no list at $LIST"
	exit 3
fi
# Resolved before the check and passed resolved: go test runs in internal/pdfops, where a relative path means another place.
OUT=$(realpath -m "$OUT")
case "$OUT/" in
"$(pwd -P)"/*) echo "VECTORMATHS verdict=NOT-RUN the output directory $OUT is inside the repository" >&2; exit 3 ;;
esac
mkdir -p "$OUT"
log=$(mktemp)
trap 'rm -f "$log"' EXIT
set +e
NIB_VECTORMATHS_LIST="$LIST" NIB_VECTORMATHS_OUT="$OUT" \
	go test ./internal/pdfops/ -run '^TestVectorMathsCorpus$' -count=1 -timeout 2h -v 2>&1 | tee "$log" | grep -E '^(VECTORMATHS|--- (FAIL|SKIP)|FAIL|ok|panic|    )'
status=${PIPESTATUS[0]}
set -e
# A listed PDF that could not be read is a run that did not measure the list.
grep -q 'NOT RUN' "$log" && status=3
exit "$status"
