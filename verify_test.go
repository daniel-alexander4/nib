package nib

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"nib/internal/pdfops"
)

// The build & verify contract lives in CONTRIBUTING.md, and this is what stops it
// becoming a description of a repo that no longer exists.
//
// It sits beside TestNoticesUpToDate for the same reason that one exists: a
// document nothing checks drifts silently, and the drift is only ever discovered
// by someone following it and finding it wrong. CLAUDE.md cannot host this
// contract — it is git-ignored here by convention, so a fresh clone would never
// see it — which is why the committed copy is the one under test.
func TestVerifyContractIsTrue(t *testing.T) {
	doc, err := os.ReadFile("CONTRIBUTING.md")
	if err != nil {
		t.Fatalf("the build/verify contract is missing: %v", err)
	}
	contract := string(doc)

	// Every tier's command must exist, be runnable, and be named in the contract.
	// All three conditions matter: a script that exists but is not executable
	// fails for the reader in a way the doc will not explain, and a script named
	// nowhere is one nobody runs.
	// winrepro.sh is not one of the three tiers — it is the out-of-loop Windows
	// harness — but it is held to the same three conditions, because as of P07.S03
	// it carries a claim nothing else in the tree can make: that a second launch
	// hands its document to the running instance on the platform where double-click
	// is the ordinary way in. A harness that quietly stopped existing would take
	// that claim with it and no tier would notice.
	for _, cmd := range []string{"build/jsdomtest.sh", "build/uirepro.sh", "build/pairrepro.sh", "build/mcastrepro.sh", "build/winrepro.sh", "build/dhtlive.sh", "build/redproof.sh", "build/ceremonyrepro.sh"} {
		info, err := os.Stat(cmd)
		if err != nil {
			t.Errorf("%s is named in the contract but does not exist: %v", cmd, err)
			continue
		}
		if info.Mode()&0o111 == 0 {
			t.Errorf("%s is not executable (mode %v); the contract tells people to run it directly", cmd, info.Mode())
		}
		if !strings.Contains(contract, cmd) {
			t.Errorf("%s exists but CONTRIBUTING.md does not name it", cmd)
		}
	}

	// dhtlive.sh must run EVERY live test, not one named test.
	//
	// It ran `-run TestLiveSelfAddressProbe` — a single literal name — and nothing
	// checked that against the package. A live test added by a later slice would be
	// gated behind NIB_LIVE_DHT, therefore skipped by `go test ./...`, therefore never
	// executed by anything at all, and every tier would stay green. That is the vacuous
	// green one level out: the harness reports a pass for the tests it happens to name.
	{
		// **Every FUNCTION with an NIB_LIVE_DHT gate, discovered, not a path written here.**
		//
		// This read one file and matched `TestLive*`. internal/cli's
		// TestTheBannerPrecedesTheSocket has a live half behind the same variable and is
		// named nothing like that, so it was skipped by `go test ./...` (variable unset) AND
		// never reached by dhtlive.sh (package not named): its live half was executed by
		// nothing, with every tier green. The guard could not see it because the guard, too,
		// named one file and one prefix.
		//
		// Per FUNCTION, not per file: rendezvous_test.go holds one gated test among a dozen
		// hermetic ones, and treating the whole file as gated demands the harness run tests
		// that `go test ./...` already runs — a guard that fails on correct code.
		var names [][]string
		var gated []string
		funcStart := regexp.MustCompile(`(?m)^func (Test\w+)\(`)
		err := filepath.Walk(".", func(path string, info os.FileInfo, werr error) error {
			// **Skip `.claude`, which holds a second session's git worktrees.** CLAUDE.md tells a
			// concurrent session to build in a worktree, and this repo's live at
			// `.claude/worktrees/<name>` — a complete second copy of the tree, gitignored and
			// therefore not source. Without this the walk finds every gated test twice, once at a
			// path no harness runs, and reports the duplicate as an unexecuted test. Found the
			// first time two sessions worked this repo at once.
			if werr == nil && info.IsDir() && (info.Name() == ".claude" || info.Name() == ".git") {
				return filepath.SkipDir
			}
			if werr != nil || info.IsDir() || !strings.HasSuffix(path, "_test.go") || path == "verify_test.go" {
				return nil
			}
			b, rerr := os.ReadFile(path)
			if rerr != nil || !bytes.Contains(b, []byte("NIB_LIVE_DHT")) {
				return nil
			}
			src := string(b)
			locs := funcStart.FindAllStringSubmatchIndex(src, -1)
			hit := false
			for n, loc := range locs {
				end := len(src)
				if n+1 < len(locs) {
					end = locs[n+1][0]
				}
				if !strings.Contains(src[loc[0]:end], "NIB_LIVE_DHT") {
					continue
				}
				names = append(names, []string{"", src[loc[2]:loc[3]]})
				hit = true
			}
			if hit {
				gated = append(gated, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("cannot walk for live tests: %v", err)
		}
		if len(gated) < 2 || len(names) == 0 {
			t.Fatalf("found %d gated function(s) across %d file(s) (%v) — the walk has gone "+
				"blind, and a blind walk reports full coverage", len(names), len(gated), gated)
		}

		harness, err := os.ReadFile("build/dhtlive.sh")
		if err != nil {
			t.Fatalf("cannot read build/dhtlive.sh: %v", err)
		}
		// Match the INVOCATION LINE, not the file.
		//
		// A whole-file `strings.Contains` is satisfied by the pattern appearing in a
		// comment — this repo's own recurring hole, previously found in `published.test.mjs`
		// and in a `.deb` guard satisfied by a word inside a comment. It also false-reds on
		// the functionally identical unquoted form. So: find the actual `go test` line, read
		// its -run pattern, and check that pattern really selects every discovered name.
		// The packages the harness RUNS must cover the packages the gated files live in — and that
		// is read off the invocation too (/pending 670 #10). This half was itself a whole-file
		// `strings.Contains` under the comment above: build/dhtlive.sh's own header names packages
		// in prose, so a package dropped from the `go test` line was still "run".
		var invocation []string
		inCommand := false // a line ending in a backslash carries the command onto the next
		for _, line := range strings.Split(string(harness), "\n") {
			l := strings.TrimSpace(line)
			if !inCommand && (strings.HasPrefix(l, "#") || !strings.Contains(l, "go test")) {
				continue
			}
			invocation = append(invocation, strings.Fields(l)...)
			inCommand = strings.HasSuffix(l, "\\")
		}
		runs := map[string]bool{}
		for _, arg := range invocation {
			runs[strings.TrimSuffix(arg, "/")] = true
		}
		for _, g := range gated {
			pkg := "./" + filepath.ToSlash(filepath.Dir(g)) + "/"
			if !runs[strings.TrimSuffix(pkg, "/")] {
				t.Errorf("%s is gated on NIB_LIVE_DHT but build/dhtlive.sh does not run %s — "+
					"`go test ./...` skips it (variable unset) and the harness never reaches "+
					"it, so it is executed by NOTHING and every tier stays green", g, pkg)
			}
		}

		var pattern string
		for _, line := range strings.Split(string(harness), "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "#") || !strings.Contains(t, "go test") {
				continue
			}
			m := regexp.MustCompile(`-run\s+'?"?([^\s'"]+)'?"?`).FindStringSubmatch(t)
			if m != nil {
				pattern = m[1]
			}
		}
		if pattern == "" {
			t.Fatal("build/dhtlive.sh has no `go test … -run` invocation line — this guard " +
				"would pass on a harness that runs nothing")
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			t.Fatalf("build/dhtlive.sh's -run pattern %q does not compile: %v", pattern, err)
		}
		for _, n := range names {
			// Go's -run is an unanchored match against the test name.
			if !re.MatchString(n[1]) {
				t.Errorf("build/dhtlive.sh runs -run %q, which does not select %s. A live "+
					"test is gated behind NIB_LIVE_DHT, so `go test ./...` skips it too — "+
					"it would be executed by NOTHING and every tier would stay green.",
					pattern, n[1])
			}
		}
	}

	// The two Go commands have no file to check, so only their presence in the
	// contract can be asserted.
	for _, cmd := range []string{"go build ./...", "go test -timeout 90m ./..."} {
		if !strings.Contains(contract, cmd) {
			t.Errorf("CONTRIBUTING.md does not name %q", cmd)
		}
	}

	// Each tier states what it CANNOT see, and that half is the one worth
	// guarding: a contract listing three commands and no blind spots invites
	// exactly the over-trust the tiering exists to prevent.
	//
	// Checked in the HARNESS FILES too, not only here. The contract sends readers to
	// "the ceiling written in test/jsdom/boot.mjs" and "the ceiling written in
	// build/uirepro.sh", and those are the copies that rot — this file is the one
	// people edit when they edit the contract, and the harness comment is the one they
	// forget. A ceiling that exists only in the document the guard reads is a ceiling
	// the guard cannot tell from a deleted one.
	for _, c := range []struct{ file, ceiling string }{
		{"CONTRIBUTING.md", "Cannot see: the client at all"},
		{"CONTRIBUTING.md", "Cannot see: anything that needs rendering"},
		{"CONTRIBUTING.md", "Cannot see: other engines"},
		{"test/jsdom/boot.mjs", "Where it stops"},
		{"build/uirepro.sh", "Where it still stops"},
		{"CONTRIBUTING.md", "Cannot see: two networks"},
		{"build/pairrepro.sh", "Where it still stops"},
		{"CONTRIBUTING.md", "Cannot see: a network"},
		{"CONTRIBUTING.md", "black-hole default route"},
		{"build/winrepro.sh", "What this harness CANNOT discharge"},
		{"build/mcastrepro.sh", "Where it still stops"},
		{"build/dhtlive.sh", "What this harness CANNOT discharge"},
		// **Tier 6, added at P08.S09 — it was in none of the three places.** The harness has
		// existed and been green since P07.S02b and appeared in neither the contract's table, nor
		// the row list below, nor here; so it could have been deleted outright with every tier
		// green and the contract silent. Its ceiling heading is "Where it stops" rather than the
		// "Where it still stops" its siblings use, and it is matched as written rather than
		// normalised: the guard's job is to find the words a reader is sent to, not to prefer a
		// house style over what the file says.
		{"build/ceremonyrepro.sh", "Where it stops"},
		// Was "Cannot see: a hop completing", pinned here while CLAUSE 22 had been completing one
		// for a whole phase — so this guard held a false ceiling in place (/pending 505).
		{"CONTRIBUTING.md", "Cannot see: a hop found without an address, or more than one hop"},
	} {
		body := contract
		if c.file != "CONTRIBUTING.md" {
			b, err := os.ReadFile(c.file)
			if err != nil {
				t.Errorf("%s is named in the contract as holding a ceiling, and is missing: %v", c.file, err)
				continue
			}
			body = string(b)
		}
		if !strings.Contains(body, c.ceiling) {
			t.Errorf("%s no longer states its ceiling (%q) — the contract sends readers there for it", c.file, c.ceiling)
		}
	}

	// The four-row TABLE, not merely the four commands somewhere in the prose.
	//
	// strings.Contains over the whole file was the entire check, so deleting the table
	// and leaving the commands mentioned in a sentence kept this green — and the table
	// is the part that pairs each command with a tier number and with what it verifies.
	// Asserted as rows so the structure has to survive, not just the words.
	// **The tier column is a LITERAL, not a loop index, and that is the fix.** This
	// built its prefix as `"| " + strconv.Itoa(i) + " | "` over i in 0..5, so it
	// matched rows 0-5 and nothing else — while CONTRIBUTING.md carries EIGHT rows.
	// `| 4b |` (`--lan`) and `| 4c |` (`--v6`) matched no prefix any iteration
	// produced, so both could be deleted from the contract with every tier green.
	// 4c is P05.S05's hermetic half of criterion 1, i.e. a phase-close criterion
	// whose harness row nothing held in place. Found by the verification SME pack
	// during P07's plan-review (/pending 279).
	for _, row := range []struct{ tier, cmd string }{
		{"0", "`go build ./...`"},
		// The timeout is part of the command, not decoration (/pending 746): `internal/pdfops` and
		// `internal/uacheck` outrun the default 10 minutes under load, and a binary killed by it
		// reports FAIL with no failing test, so a row that dropped it would name a gate that goes red
		// over green code. 90 minutes since /pending 839: `internal/pdfops` outran 40 the same way.
		{"1", "`go test -timeout 90m ./...`"},
		{"2", "`./build/jsdomtest.sh`"},
		{"3", "`./build/uirepro.sh`"},
		{"4", "`./build/pairrepro.sh`"},
		{"4b", "`./build/pairrepro.sh --lan`"},
		{"4c", "`./build/pairrepro.sh --v6`"},
		{"4d", "`./build/pairrepro.sh -n 4`"},
		{"5", "`./build/mcastrepro.sh`"},
		{"6", "`./build/ceremonyrepro.sh`"},
	} {
		want := "| " + row.tier + " | " + row.cmd
		if !strings.Contains(contract, want) {
			t.Errorf("the tier table has lost its row %s (%q) — the commands may still be named in prose, which is what made this check pass over a deleted table", row.tier, want)
		}
	}

	// The REPLAY SET is counted here, outside the harness that reads it.
	//
	// docs/red-proofs.md says in prose that two rows are recorded. Nothing counted the
	// directory, and `redproof.sh` prints "(none)" and exits 0 on an empty one — so deleting
	// both pairs left the doc asserting two and the harness reporting no error. That is V2:
	// a rule inventory whose count lives only inside the thing it describes.
	//
	// A floor rather than an equality, because adding a row is the direction this should
	// move in and should not need a test edit; losing one is the direction that must fail.
	{
		rows, err := filepath.Glob("test/redproofs/*.sh")
		if err != nil {
			t.Fatal(err)
		}
		// The floor moves with the set, and that is the point of a floor. It was 2
		// when two rows existed; leaving it there while the set grew would have
		// tolerated losing four of six silently, which is the same shape as the
		// prose count it replaced — a number that stops describing the thing it
		// counts. Raising it is the tax a new row pays.
		//
		// **What this count cannot see, stated so nobody reads it as more than it is:**
		// a row that EXISTS but no longer re-proves. `zone-bypasses-reserved` was
		// recorded with its patch reversed — it applied the fix rather than the defect —
		// so it had never been a valid row, and this count was satisfied by it for as
		// long as it sat there. Only `./build/redproof.sh <name>` can tell a row from a
		// file, and running the whole set is a minutes-long job that belongs in a sweep
		// rather than in `go test`. **The gap is still here and it is no longer without a
		// door:** `./build/redproof.sh --all` is that sweep's one command (v1.117.156),
		// added when the set was first replayed whole and EIGHT of its eighty-one rows
		// turned out to be invalid — seven stale patches and one whose EXPECT token no
		// longer matched. This count had been satisfied by all eight for as long as their
		// files existed, which is the paragraph above, measured.
		// **And the tax went unpaid, which is why there is a second arm below.** This
		// constant last moved at v1.117.50, to 27. P05.S05-S12 and the phase close then
		// added NINE rows without touching it, so on the tree that shipped P05 this check
		// would have tolerated losing nine of thirty-six — the exact erosion the paragraph
		// above says a floor prevents. The original reasoning is refuted by measurement:
		// an edit that does not HAVE to happen is an edit that does not happen. So the
		// count is bounded on both sides now. It still fails when a row disappears, and it
		// fails when the set outgrows it, naming the number to write.
		const recorded = 618
		if len(rows) < recorded {
			t.Errorf("test/redproofs holds %d replayable row(s), want at least %d; "+
				"build/redproof.sh reports no error on an empty directory, so a row that "+
				"disappears is invisible to everything except this count",
				len(rows), recorded)
		}
		if len(rows) > recorded {
			t.Errorf("test/redproofs holds %d replayable row(s) and this constant says %d: "+
				"raise it to %d in the same commit as the new row. A floor that stops moving "+
				"stops describing the set — at 27 against 36, nine rows could have been "+
				"deleted with nothing failing.",
				len(rows), recorded, len(rows))
		}
		for _, r := range rows {
			body, rerr := os.ReadFile(r)
			if rerr != nil {
				t.Fatal(rerr)
			}
			// Every row must name the token its check prints. A row without one is
			// satisfied by the check having been deleted — the defect this file's own
			// ledger exists to make impossible.
			if !strings.Contains(string(body), "EXPECT=") {
				t.Errorf("%s records no EXPECT token, so its replay is satisfied by any "+
					"non-zero exit — including a check that no longer exists", r)
			}
			patch := strings.TrimSuffix(r, ".sh") + ".patch"
			if _, perr := os.Stat(patch); perr != nil {
				t.Errorf("%s has no matching .patch: %v", r, perr)
			}
		}

		// And the OTHER direction: a `.patch` with no `.sh`.
		//
		// The loop above walks the drivers, so a patch left behind when a row is renamed is
		// invisible to it — it satisfies nothing and nothing complains. **Produced for real
		// while writing P07.S05a**: a row was recorded as `completeness-gated-on-a-claim`,
		// renamed to `-on-a-signature` when the first patch would not build, and the original
		// patch sat in the directory afterwards looking exactly like a row.
		//
		// It matters because a stray patch is not inert: `redproof.sh --all` reports on the
		// rows it finds, so an orphan reads as coverage to anyone counting files rather than
		// replays.
		patches, perr := filepath.Glob("test/redproofs/*.patch")
		if perr != nil {
			t.Fatal(perr)
		}
		for _, pf := range patches {
			if _, serr := os.Stat(strings.TrimSuffix(pf, ".patch") + ".sh"); serr != nil {
				t.Errorf("%s has no matching .sh, so it is a defect nothing replays — delete "+
					"it, or write the driver it was recorded for", pf)
			}
			// **A patch must contain ONLY the defect it names (/pending 278).**
			//
			// The harness structurally cannot see this: a red proof asserts that a defect makes a
			// check fail, never that the patch contains nothing else. Four rows were once
			// generated with a bare `git diff` while `test/redproofs/*.patch` are themselves
			// tracked, so each regeneration swept the previous ones in — one came out at 214 lines
			// and six hunks for a one-comment mutation, and all four still replayed GREEN. Every
			// check passed and every row was wrong about what it recorded.
			//
			// Two arms, and the second is the specific one. A patch touching more than one file is
			// almost always the bare-`git diff` mistake; a patch touching `test/redproofs/` is
			// that mistake exactly, and it stays detectable even if a legitimate multi-file
			// mutation is ever needed.
			body, berr := os.ReadFile(pf)
			if berr != nil {
				t.Fatal(berr)
			}
			// Counted on `+++`, not on `diff --git`. Four rows in the set are hand-written
			// unified diffs with no git header at all — they apply, they replay red, and a
			// header-based count reported every one of them as touching ZERO files, which is a
			// guard that fires on the wrong thing while missing what it was written for.
			files, self := 0, false
			for _, ln := range strings.Split(string(body), "\n") {
				if !strings.HasPrefix(ln, "+++ ") {
					continue
				}
				files++
				if strings.Contains(ln, "test/redproofs/") {
					self = true
				}
			}
			if files != 1 {
				t.Errorf("%s patches %d files; a red proof plants ONE defect, and a patch with "+
					"more is the bare-`git diff` mistake that once swept four rows into each "+
					"other while every one of them still replayed green", pf, files)
			}
			if self {
				t.Errorf("%s patches a file under test/redproofs/ — it was generated with a bare "+
					"`git diff` and captured other rows' patches as part of its own defect. Use "+
					"`git diff -- <the one file>`", pf)
			}
		}
	}

	// The "proven red at least once" claim needs a record behind it.
	//
	// This is the V1 shape in the file that teaches V1: the sentence was guarded (it is
	// in `contract`, so a deletion would fail the ceiling checks above) while the FACT it
	// asserts was backed by nothing a reader could check. docs/red-proofs.md is that
	// record; a claim of having been proven red, with no ledger, is a claim nobody can
	// audit and therefore one nobody should believe.
	if strings.Contains(contract, "proven red") {
		ledger, err := os.ReadFile("docs/red-proofs.md")
		if err != nil {
			t.Fatalf("CONTRIBUTING.md claims every tier has been proven red, and docs/red-proofs.md — the record of it — is missing: %v", err)
		}
		for _, tier := range []string{"Tier 1", "Tier 2", "Tier 3", "Tier 4", "Tier 5", "Tier 6"} {
			if !strings.Contains(string(ledger), tier) {
				t.Errorf("docs/red-proofs.md has no entries for %s, so the contract's claim is unbacked for that tier", tier)
			}
		}
		// **And a REPLAYABLE row per tier, not only a heading (/pending 505).** The loop above
		// skipped Tier 6 for as long as the tier existed, and a mention in prose satisfies it
		// either way. `test/redproofs/*.sh` is what `redproof.sh` can re-run, so each tier that
		// has rows must keep at least one.
		//
		// Tier 5 is the declared exception: its red proofs are recorded in the ledger's tables
		// (`docs/red-proofs.md`, "Tier 5 — ./build/mcastrepro.sh") and none has been captured as
		// a replayable row, because `mcastrepro.sh` needs an unprivileged network namespace the
		// replay harness does not assume. That is a real gap and it is named here, not hidden.
		rows, gerr := filepath.Glob("test/redproofs/*.sh")
		if gerr != nil {
			t.Fatal(gerr)
		}
		perTier := map[string]int{}
		tierRe := regexp.MustCompile(`(?m)^TIER="tier ([0-9]+)`)
		for _, r := range rows {
			b, rerr := os.ReadFile(r)
			if rerr != nil {
				t.Fatal(rerr)
			}
			if m := tierRe.FindSubmatch(b); m != nil {
				perTier[string(m[1])]++
			}
		}
		for _, n := range []string{"1", "2", "3", "4", "6"} {
			if perTier[n] == 0 {
				t.Errorf("test/redproofs/ has no replayable row for tier %s — the contract's \"proven red\" claim for that tier is backed by prose nobody can re-run (rows per tier: %v)", n, perTier)
			}
		}
	}
}

// The .deb declares that nib needs a browser, and names the same ones nib looks for.
//
// nfpm.yaml had no dependency stanza at all while its own description said nib "runs a
// loopback-only web app in a chromeless browser window" — so installing on a machine with
// no browser SUCCEEDED, nib started, bound its loopback port, and had no way to display
// itself. The user sees a process that did nothing, which is the worst shape a missing
// dependency can take: not an error, an absence.
//
// The candidate names are checked against internal/browser's OWN list rather than against
// a literal here. That is the point of the test: the packaging and the code that does the
// looking are two statements of the same fact, and a browser added to one and not the
// other is exactly the drift that produces a package recommending something nib will
// never launch.
// A red proof asserts that a defect makes a check fail. It does NOT assert that the
// patch contains only the defect — and it structurally cannot, because a patch carrying
// extra hunks still applies and the PROVE command still fails for its own reason and
// prints its own EXPECT.
//
// That gap was not theoretical. Four P07.S08 rows were generated with a bare `git diff`
// while `test/redproofs/*.patch` are themselves TRACKED, so each regeneration swept the
// previously-rewritten patches into the next; one reached 214 lines and six hunks for a
// one-comment mutation, and all four replayed green in that state.
//
// One file per patch was already true of all 71 — a rule the set obeyed and nothing
// enforced, which is the definition of the thing that drifts.
func TestEveryRedProofPatchTouchesOneFile(t *testing.T) {
	patches, err := filepath.Glob("test/redproofs/*.patch")
	if err != nil {
		t.Fatal(err)
	}
	if len(patches) < 2 {
		t.Fatalf("found %d red-proof patches — this scan is not reading the directory, so "+
			"every assertion below would pass over nothing", len(patches))
	}
	for _, p := range patches {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var files []string
		for _, ln := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(ln, "+++ ") {
				files = append(files, strings.TrimPrefix(ln, "+++ "))
			}
		}
		if len(files) != 1 {
			t.Errorf("%s patches %d files, want 1 — a red proof whose patch carries more than "+
				"its own defect still replays green, because the check fails for its own reason "+
				"either way. Regenerate it with `git diff -- <one file>`. Files: %v",
				filepath.Base(p), len(files), files)
		}
	}
}

func TestPackageDeclaresABrowser(t *testing.T) {
	spec, err := os.ReadFile("build/nfpm.yaml")
	if err != nil {
		t.Fatalf("the package spec is missing: %v", err)
	}
	// COMMENT LINES STRIPPED FIRST. Without that, this whole check is satisfied by the
	// paragraph above the stanza explaining why the stanza exists — a mention is not a
	// declaration, and the prose here is unusually long precisely because the reasoning
	// matters. Caught by red-proving it: deleting the recommends block left the comment
	// behind, and the xdg-utils check went on passing.
	var live []string
	for _, line := range strings.Split(string(spec), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			live = append(live, line)
		}
	}
	pkg := strings.Join(live, "\n")
	if !strings.Contains(pkg, "recommends:") && !strings.Contains(pkg, "depends:") {
		t.Fatal("build/nfpm.yaml declares no dependencies, yet its own description says nib runs its UI in a browser window — installing with no browser leaves a process that starts and cannot show itself")
	}
	// xdg-utils is the OTHER route: with no Chromium-family binary, Open() falls back to
	// xdg-open, which is in that package.
	if !strings.Contains(pkg, "xdg-utils") {
		t.Error("build/nfpm.yaml does not mention xdg-utils — it is the fallback route internal/browser.tabOpener uses when no Chromium-family browser is found")
	}
	src, err := os.ReadFile("internal/browser/browser.go")
	if err != nil {
		t.Fatal(err)
	}
	// The Linux candidates, read out of the switch arm that serves this package's
	// platform. A name nib hunts for and the package never mentions is a machine where
	// nib would have worked and apt did not say so.
	linux := string(src)
	// The Linux arm is `default:`, not `case "linux"` — chromiumCandidates serves "linux
	// and friends" from the default branch. The first draft looked for the case label,
	// found nothing, and said so: its own stimulus assertion is what caught the wrong
	// assumption rather than letting the comparison below run over an empty list.
	at := strings.Index(linux, "default: // linux and friends")
	if at == -1 {
		t.Fatal("chromiumCandidates' linux arm is not where this check looks (it read the `default:` branch) — the comparison below would run over an empty list")
	}
	arm := linux[at:]
	if end := strings.Index(arm, "}"); end != -1 {
		arm = arm[:end]
	}
	names := regexp.MustCompile(`"([a-z0-9-]+)"`).FindAllStringSubmatch(arm, -1)
	if len(names) < 3 {
		t.Fatalf("only %d browser names parsed out of chromiumCandidates' linux arm — the scan is not reading it", len(names))
	}
	var unmentioned []string
	for _, m := range names {
		if !strings.Contains(pkg, m[1]) {
			unmentioned = append(unmentioned, m[1])
		}
	}
	// Not every candidate needs to be a Debian package name — google-chrome-stable is,
	// microsoft-edge and brave-browser ship their own repos — so this reports rather than
	// demands the whole set, and fails only if NONE of them is named.
	if len(unmentioned) == len(names) {
		t.Errorf("build/nfpm.yaml names none of the browsers nib actually looks for (%v) — whatever it recommends, nib will not launch it in app mode", unmentioned)
	}
}

// TestSourceIsFormatted keeps gofmt drift from accumulating silently.
//
// Three files were unformatted when this was added, one of them for long enough
// that a full-repo review reported the repo had exactly one — the count was wrong
// because nothing measured it. Formatting is not a quality bar worth arguing about;
// it is worth a guard precisely because it is mechanical, and a guard costs less
// than the recurring question of whether it matters.
//
// Reports every offender rather than the first, so one run fixes the set.
// gofmtCmd lists the source gofmt should check, EXCLUDING dot-directories.
//
// `gofmt -l .` walks into `.claude/worktrees/<name>` — another session's git worktree, a full
// second copy of this tree (CLAUDE.md's rule for two sessions on one repo). cmd/gofmt skips
// dot-prefixed FILES, not dot-prefixed DIRECTORIES, so today it is only clean by luck: a
// concurrent session with an unformatted buffer on disk reddens this test in THIS tree, naming a
// path nobody here owns. The three repo walks this file's siblings do were fixed the same way.
func gofmtCmd() *exec.Cmd {
	args := []string{"-l"}
	ents, err := os.ReadDir(".")
	if err != nil {
		return exec.Command("gofmt", "-l", ".")
	}
	for _, e := range ents {
		n := e.Name()
		// third_party/ is upstream code kept byte-identical to its release except where its
		// NOTICE.nib says (ADR-066, TestTheLibraryPatchIsReadGoAndLexGoOnlyAsItsNoticeSays): upstream's own
		// formatting is part of what that guard compares, so gofmt must not own it.
		if strings.HasPrefix(n, ".") || n == "third_party" {
			continue
		}
		if e.IsDir() || strings.HasSuffix(n, ".go") {
			args = append(args, n)
		}
	}
	return exec.Command("gofmt", args...)
}

func TestSourceIsFormatted(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not on PATH (a toolchain-less environment); formatting is unchecked here")
	}
	out, err := gofmtCmd().Output()
	if err != nil {
		t.Fatalf("gofmt -l: %v", err)
	}
	var bad []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		// An upstream copy kept byte-identical for comparison (a `testdata/` directory carrying a
		// NOTICE.nib, e.g. /pending 759's original digitorus reader) is not nib's code to format;
		// the go tool never builds testdata, and TestTheOriginalReaderCopyIsUpstreamUnchanged owns it.
		if strings.Contains(line, "/testdata/") {
			if _, err := os.Stat(filepath.Join(filepath.Dir(line), "NOTICE.nib")); err == nil {
				continue
			}
		}
		bad = append(bad, line)
	}
	if len(bad) > 0 {
		t.Errorf("unformatted files (run: gofmt -w .):\n  %s", strings.Join(bad, "\n  "))
	}
}

// TestDocsREADMEMatchesTheCaps keeps the README's cap figures from drifting off the
// constants they describe.
//
// **Numbers, not prose.** Seven of the P05 phase-close review's findings were comments
// that outlived their code, and a README paragraph is the same failure with a wider
// audience — but a guard over prose is a guard that fails on rewording, gets loosened,
// and then guards nothing. What can be checked mechanically is the part a reader will
// act on: "eight documents, or 512 MB of them". If someone raises maxOpenBytes and the
// README still says 512, a user plans around a number that is not true.
//
// The same shape verify_test.go already uses for the tier table: assert that what the
// document states is what the code does, for the states that are checkable.
// The README's -w/--in-place list names every command that actually offers it.
//
// It named two — optimize and sanitize — while ten wire the flag. Someone reading the
// README would not know that `nib rotate -w *.pdf` works, and someone changing the set has
// nothing telling them the README exists. The list drifted because keeping it accurate was
// nobody's job in particular; this makes it the compiler's.
//
// Derived from the flag registration, which is the mechanical marker: a command supports
// -w exactly when it calls inPlaceFlag. The stdin/`-` list in the same section is NOT
// guarded here and that is a real gap, named rather than left silent — reading from stdin
// has no single marker (it goes through readInput, singleInput and runTransform in
// different shapes), so deriving it would mean a scan that is wrong in a way nobody
// notices, which is worse than an unguarded sentence.
func TestREADMEListsEveryInPlaceCommand(t *testing.T) {
	src, err := os.ReadFile("internal/cli/commands.go")
	if err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}

	// Walk the file remembering the enclosing `func cmdX`, and record those that register
	// the in-place flag.
	var cmds []string
	cur := ""
	fnRe := regexp.MustCompile(`^func cmd([A-Za-z]+)\(`)
	for _, line := range strings.Split(string(src), "\n") {
		if m := fnRe.FindStringSubmatch(line); m != nil {
			cur = strings.ToLower(m[1])
		}
		if strings.Contains(line, "inPlaceFlag(fs") && cur != "" {
			cmds = append(cmds, cur)
			cur = "" // one registration per command
		}
	}
	// The stimulus. A scan that matched nothing would report the README complete forever.
	if len(cmds) < 5 {
		t.Fatalf("only %d in-place commands found in internal/cli/commands.go — the scan is not reading it", len(cmds))
	}

	// The sentence that lists them, so a command named anywhere else in the README (in the
	// command table, say) does not count as documented here.
	at := strings.Index(string(readme), "`--in-place` to rewrite each file")
	if at == -1 {
		t.Fatal("the README no longer has the in-place paragraph this checks")
	}
	start := strings.LastIndex(string(readme)[:at], "\n\n")
	para := string(readme)[start:at]

	var missing []string
	for _, c := range cmds {
		if !strings.Contains(para, "`"+c+"`") {
			missing = append(missing, c)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("these commands take -w/--in-place and the README's list does not name them: %s", strings.Join(missing, ", "))
	}
}

func TestDocsREADMEMatchesTheCaps(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("internal/server/server.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(readme)

	// The stimulus: the README must actually describe the caps, or every assertion
	// below is a scan over a document that says nothing — health reported over silence.
	if !strings.Contains(text, "whichever comes first") {
		t.Fatal("the README no longer describes the open-document caps, so this guard covers nothing")
	}

	for _, c := range []struct{ decl, phrase, what string }{
		{"maxOpenDocs = 8", "eight documents", "the document-count cap"},
		{"maxOpenBytes = 512 << 20", "512 MB", "the aggregate byte ceiling"},
	} {
		if !strings.Contains(string(src), c.decl) {
			t.Errorf("%s is no longer `%s` — the README's figure is now describing something else", c.what, c.decl)
		}
		if !strings.Contains(text, c.phrase) {
			t.Errorf("the README does not state %s as %q — a reader plans around a number that is not true", c.what, c.phrase)
		}
	}
}

// TestEveryPlatformCompiles is the guard that was missing when `nib.exe` stopped existing.
//
// internal/discovery called syscall.SetsockoptInt with an `int` fd, which is a
// syscall.Handle on Windows, so `GOOS=windows go build ./cmd/nib` failed and the binary
// could not be produced AT ALL — on the platform whose `nib register` command exists only
// for it. Every tier stayed green, because every tier builds for the host.
//
// The cost is three cross-compiles of a small tree and two of its tests; the thing it catches is the whole
// product missing on a platform the README documents.
func TestEveryPlatformCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping cross-compile guard under -short")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	for _, goos := range []string{"windows", "darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			cmd := exec.Command("go", "build", "-o", filepath.Join(t.TempDir(), "out"), "./cmd/nib")
			cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=amd64", "CGO_ENABLED=0")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("GOOS=%s does not build:\n%s", goos, out)
			}
			if goos == "linux" {
				return // this suite is that compile
			}
			// The test files too: `go build` never opens them, and three packages' had stopped compiling off Linux while
			// CONTRIBUTING.md said they were clean (found 2026-12-30).
			vet := exec.Command("go", "vet", "./...")
			vet.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=amd64", "CGO_ENABLED=0")
			if out, err := vet.CombinedOutput(); err != nil {
				t.Errorf("GOOS=%s go vet ./... is not clean:\n%s", goos, out)
			}
		})
	}
}

// TestNoBuildTaggedSiblingIsAStub. Build-tagged shims exist in this tree, and mcast.go's
// own note names the hazard they carry: "a no-op sibling is the shape that already shipped
// one silent defect here (ReplaceOthers returning 0 off Linux)". That note argued against
// having them at all, and the result was worse — no Windows binary. So: have them, and
// assert that a deliberate gap is DECLARED rather than merely present.
//
// **The table is checked for COMPLETENESS, not only for agreement** — `/pending 516`, ADR-009: copies
// checked against each other say nothing about a site added without one. This guard was written when two
// pairs existed and its own first line said "two"; four more landed afterwards — `convertproc_*`, whose
// Windows half ends a converter's process tree and has never run on Windows, among them — and every one
// of them sat outside the only check that reads them. So the platform-tagged files are ENUMERATED from
// the tree, and a file with no row here fails.
func TestNoBuildTaggedSiblingIsAStub(t *testing.T) {
	// setReuseAddr must do the real thing on both platforms; oNoFollow is genuinely
	// unavailable on Windows and its file must say so in as many words.
	must := map[string]string{
		"internal/discovery/reuseaddr_unix.go":    "SetsockoptInt",
		"internal/discovery/reuseaddr_windows.go": "SetsockoptInt",
		"internal/cli/nofollow_unix.go":           "O_NONBLOCK",
		"internal/cli/nofollow_windows.go":        "real gap",
		// A converter's cancellation kills the whole tree on both: the process group on Unix, and on
		// Windows an argv built where a Linux machine can test it (`convertproc.go`).
		"internal/pdfops/convertproc_unix.go":    "Setpgid",
		"internal/pdfops/convertproc_windows.go": "taskkillCommand",
		// A Nib that `nib watch --do open` launches is in a process group of its own on both, so the
		// Ctrl-C that stops the watch does not close the window it opened (/pending 403).
		"internal/cli/watchopen_unix.go":    "Setpgid",
		"internal/cli/watchopen_windows.go": "CREATE_NEW_PROCESS_GROUP",
		// The association verbs answer on every platform; off Windows the answer is a real message
		// naming where the association comes from instead, never a silent success.
		"internal/cli/register_windows.go": "registry.CreateKey",
		"internal/cli/register_other.go":   "only needed on Windows",
		// A gateway nib cannot find is ErrNoGateway — the real error, never 0.0.0.0.
		"internal/portmap/gateway_linux.go": "/proc/net/route",
		"internal/portmap/gateway_other.go": "ErrNoGateway",
		// Windows has no single filesystem root; off Windows "/" is one and no jump list is needed.
		"internal/server/roots_windows.go": "GetLogicalDrives",
		"internal/server/roots_other.go":   "already contains every mounted",
		// Who owns the connection a launch key is traded on (ADR-157): Linux asks the kernel's
		// socket diagnostics; elsewhere nothing names a TCP socket's owner, and the file says so.
		"internal/peercred/peercred_linux.go": "syscall.AF_NETLINK",
		"internal/peercred/peercred_other.go": "ADR-157's declared gap",
		// The system Downloads folder and the default browser (ADR-102): Windows asks the shell and
		// the registry; elsewhere the desktop's own file is parsed, and macOS's unread default
		// browser is a gap the file declares.
		"internal/browser/sysfolders_windows.go": "KnownFolderPath",
		"internal/browser/sysfolders_other.go":   "xdgUserDir",
		// The vault's cross-process lock (ADR-154): the kernel's own on both, never a marker file.
		// The primitive itself is `internal/filelock`'s since ADR-185 (the temp door shares it); the vault's
		// siblings delegate to it.
		"internal/filelock/filelock_other.go":   "unix.Flock",
		"internal/filelock/filelock_windows.go": "windows.LockFileEx",
		// A converter's memory ceiling (ADR-185): Linux sums the group's resident set from /proc and lowers its
		// priority; elsewhere the constant says the ceiling is unenforced and a sentence says so.
		"internal/pdfops/rsswatch_linux.go": "PRIO_PGRP",
		"internal/pdfops/rsswatch_other.go": "CeilingUnenforcedNote",
		// The temp door (ADR-185): ownership from the stat on Unix, the ACL's declared gap on Windows; an
		// orphaned converter group found in /proc on Linux, a declared gap (ReapSupported false) elsewhere.
		"internal/tempdir/owner_unix.go":    "syscall.Stat_t",
		"internal/tempdir/owner_windows.go": "declared gap",
		"internal/tempdir/reap_linux.go":    "/proc",
		"internal/tempdir/reap_other.go":    "ReapSupported",
	}
	for path, want := range must {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s is gone — if the shim was collapsed, check that every GOOS still "+
				"builds (TestEveryPlatformCompiles) and delete this row deliberately: %v",
				path, err)
			continue
		}
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("%s no longer contains %q — a build-tagged sibling that quietly stopped "+
				"doing its job is invisible to every tier that builds for the host", path, want)
		}
		if !bytes.Contains(b, []byte("//go:build")) {
			t.Errorf("%s has no build tag, so both siblings compile into every build", path)
		}
	}

	// Every platform-tagged source file in the tree has a row above. Tags that select on something
	// other than a platform (`embedkeys`, `ignore`) are a different thing and are not swept in.
	platform := regexp.MustCompile(`(?m)^//go:build .*\b(windows|linux|darwin)\b`)
	err := filepath.Walk(".", func(path string, info os.FileInfo, werr error) error {
		if werr == nil && info.IsDir() && (info.Name() == ".claude" || info.Name() == ".git") {
			return filepath.SkipDir // a second session's worktree is a copy of this tree, not source
		}
		if werr != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil || !platform.Match(b) {
			return nil
		}
		if _, ok := must[filepath.ToSlash(path)]; !ok {
			t.Errorf("%s is built for one platform and has no row in this guard — the only check that "+
				"reads these files cannot read one it does not name, and a sibling nobody reads is one "+
				"that can quietly become a no-op on the platform no tier builds for. Add a row naming "+
				"the API call it must keep making, or the words in which it declares its gap.", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking the tree for platform-tagged files: %v", err)
	}
}

// /pending 424 — `pairrepro.sh` stated a ceiling it contradicted ninety-five lines later.
//
// The guard above pins that each harness CARRIES its ceiling section. Nothing checked that
// the ceiling it states agrees with the gate it enforces — so `--lan` was documented as
// N=2-only at the top of the file, accepted at any N ninety-five lines down, advertised as
// `--lan -n 4` / `-n 9` by CONTRIBUTING.md row 4b, and recorded green at nine parties by
// ADR-011. Four places, one of them wrong, and the wrong one is the first a reader meets.
//
// **This is the failure mode CONTRIBUTING.md's own row 4b already records about itself** —
// it claimed "currently RED against shipped code" for four phases after that was fixed, and
// a real red then went unnoticed for four commits because readers had been told to expect
// one. A harness whose contract misstates it is a harness whose output nobody reads.
//
// Narrow by construction: it asserts only that the file does not call `--lan` N=2-only while
// refusing `--v6` alone. It cannot see a ceiling that is wrong in some other way, and there
// is no general check for that.
func TestPairreproDoesNotStateACeilingItDoesNotEnforce(t *testing.T) {
	b, err := os.ReadFile("build/pairrepro.sh")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)

	// The stimulus: the gate this is checked against must still be there.
	if !strings.Contains(src, "--v6 is N=2-only") {
		t.Fatal("the --v6 refusal is gone from pairrepro.sh — this test would otherwise pass " +
			"over a file with no gate to disagree with")
	}
	if !strings.Contains(src, "--lan` accepts any N") {
		t.Fatal("pairrepro.sh no longer records that --lan accepts any N; if that changed, this " +
			"guard is asserting the wrong direction and must be re-derived rather than deleted")
	}
	if strings.Contains(src, "`--lan` and `--v6` are N=2-only") {
		t.Error("pairrepro.sh says `--lan` and `--v6` are N=2-only. Its own gate refuses --v6 " +
			"alone, CONTRIBUTING.md row 4b advertises `--lan -n 4` and `-n 9`, and ADR-011 " +
			"records `--lan -n 9` green — so the first ceiling a reader meets is the one that " +
			"is wrong, and it is the reason they were sent to this file (/pending 424).")
	}
}

// TestEveryHarnessThatMakesATempDirTearsItDown — /pending 518.
//
// A harness that calls `mktemp` and sets no EXIT trap leaks its scratch space on EVERY run,
// green and red alike, and nothing in the tree notices because nothing in the tree looks at
// /tmp. **Measured**: `build/mcastrepro.sh` compiled two Go test binaries into a `mktemp -d`
// it never removed — `discovery.test` at 6 MB and `server.test` at 45 MB — and two such
// directories were already on the development machine when this was written. Every other
// harness had a trap; that one had been written without and read as complete for as long as
// it had existed, because the symptom is somebody else's disk.
//
// It asserts the TRAP, not the `rm`, because the `rm` is unreachable on the path that matters:
// these harnesses set `-e` and call a `fail` that exits, so a cleanup written as the last line
// of the script runs on exactly the runs that did not need it.
//
// # What it cannot see, stated so the green is not read as more than it is
//
//   - Whether the handler actually removes the thing. A trap that prints and returns satisfies
//     this; the tier's own comment is what says which of `$WORK` and the log it keeps on a red.
//   - Whether the removal RUNS. The second arm below proves a removal is WRITTEN for a
//     trap-unreachable `mktemp`; only a run proves it fires, and `/pending 561`'s close records
//     the before/after measurement that did.
//
// # The second arm — a `mktemp` the trap cannot reach (/pending 561)
//
// The blind spot this guard declared for its first six weeks was a `mktemp` taken BEFORE the trap
// is installed and then `exec`ed past, which no trap in that shell can ever run. `pairrepro.sh`
// did exactly that: its `--lan` branch built `nib` into `PREBUILT="$(mktemp -d)/nib"` and then
// `exec`ed into the namespace — twice, since the inner shell `exec`s this script again — so the
// trap further down was never reached. **Measured on the development machine: 5 leaked
// directories, 510 MB, one per `--lan` run at ~102 MB each.**
//
// So where a script has `mktemp` → `exec` → `trap … EXIT` in that order, the variable the
// `mktemp` was assigned to must appear on some `rm -rf` line. That is the "named at the site"
// convention this repo uses everywhere else: it does not prove the removal runs, and it does
// prove somebody wrote one and said which path it covers.
func TestEveryHarnessThatMakesATempDirTearsItDown(t *testing.T) {
	scripts, err := filepath.Glob("build/*.sh")
	if err != nil {
		t.Fatal(err)
	}
	// A floor, or a glob that matched nothing reports every harness healthy.
	if len(scripts) < 8 {
		t.Fatalf("found %d script(s) under build/; the set is a dozen or so, so this scan is "+
			"reading the wrong directory and a clean result would mean nothing", len(scripts))
	}
	var checked int
	for _, s := range scripts {
		b, rerr := os.ReadFile(s)
		if rerr != nil {
			t.Fatal(rerr)
		}
		src := string(b)
		if !strings.Contains(src, "mktemp") {
			continue
		}
		checked++
		if !regexp.MustCompile(`(?m)^\s*trap\s+\S.*\bEXIT\b`).MatchString(src) {
			t.Errorf("%s calls mktemp and sets no EXIT trap, so its scratch space survives every "+
				"run — the green ones too. mcastrepro.sh leaked 50 MB a run this way and nothing "+
				"in the tree could tell you. Add `trap <handler> EXIT`; keep whatever the run "+
				"needs for diagnosis and say in the handler which half that is.", s)
		}
	}
	// Second arm: a mktemp the trap cannot reach. See the doc above for why the test is
	// "a removal is written" rather than "a removal runs".
	var (
		assign  = regexp.MustCompile(`(?m)^\s*(\w+)=.*\$\(\s*mktemp\b`)
		trapRe  = regexp.MustCompile(`(?m)^\s*trap\s+\S.*\bEXIT\b`)
		execRe  = regexp.MustCompile(`(?m)^\s*exec\s`)
		unreach int
	)
	for _, sc := range scripts {
		b, rerr := os.ReadFile(sc)
		if rerr != nil {
			t.Fatal(rerr)
		}
		src := string(b)
		trap := trapRe.FindStringIndex(src)
		if trap == nil {
			continue // the first arm already reported it
		}
		for _, m := range assign.FindAllStringSubmatchIndex(src, -1) {
			if m[0] > trap[0] {
				continue // taken after the trap is installed: reachable
			}
			ex := execRe.FindStringIndex(src[m[1]:trap[0]])
			if ex == nil {
				continue // no exec between them, so the trap still runs in this shell
			}
			unreach++
			name := src[m[2]:m[3]]
			if !regexp.MustCompile(`rm\s+-rf[^\n]*` + regexp.QuoteMeta(name)).MatchString(src) {
				t.Errorf("%s takes a mktemp into $%s and then execs before its EXIT trap is "+
					"installed, so no trap in that shell can ever remove it — and no `rm -rf` "+
					"in the file names $%s either. pairrepro.sh leaked 510 MB across five runs "+
					"this way (/pending 561). Hand the path to the process that does have a "+
					"trap, and name it in that handler.", sc, name, name)
			}
		}
	}
	// A floor for the second arm too: it is a narrow shape, and zero matches would mean the
	// three regexps stopped agreeing with the scripts rather than that the shape is gone.
	if unreach < 1 {
		t.Errorf("no build script was found to take a mktemp and exec before its EXIT trap; " +
			"pairrepro.sh's --lan branch does exactly that, so this arm is matching nothing " +
			"and its green says nothing")
	}
	// The other floor: eight harnesses use mktemp today. Zero would mean the scan matched no
	// script and every one of them passed by being looked at by nothing.
	if checked < 6 {
		t.Fatalf("only %d build script(s) were found to call mktemp; at least 8 do "+
			"(mcastrepro, uirepro, pairrepro, ceremonyrepro, winrepro, dhtlive, gen-notices, "+
			"redproof) — the scan is not reading the scripts", checked)
	}
}

// /pending 416 — every navigation path the README gives must start at a tab that exists.
//
// The README is the file a new user reads, and six of its clusters described a UI that had
// been replaced: a ⚙ gear menu (gone at ADR-025, surviving in the markup only in two
// comments saying so), a Collaborate → Originate/Receive toggle (gone at v1.126.1), a
// Settings → Layout picker `vault.go` says in as many words "was never built in the
// client", Undo/Redo buttons, an Edit tab, and a single-instance caveat the same file
// contradicts three hundred lines later.
//
// **Self-maintaining by construction, which is why it is this and not a denylist of removed
// names.** It reads the tab labels out of the markup and requires every `**X → ` path in the
// README to start at one of them. Rename a tab and it fires; document a menu that no longer
// exists and it fires. A list of forbidden words would have caught the gear menu and nothing
// after it.
//
// It found one the manual pass missed, before it was even committed: `(Collaborate → Receive
// → …)` inside parentheses, which is why the pattern takes that form too.
//
// What it cannot see: a path whose FIRST hop is right and whose later hops are not
// (`**File → a menu that went away…**`). That needs the panel contents, a wider scan than
// this one, and it is not written.
func TestREADMENavigationPathsStartAtRealTabs(t *testing.T) {
	markup, err := os.ReadFile(filepath.Join("web", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	tabs := map[string]bool{}
	for _, m := range regexp.MustCompile(`<button class="modetab" data-tab="[a-z]+">([^<]+)</button>`).
		FindAllStringSubmatch(string(markup), -1) {
		tabs[m[1]] = true
	}
	if len(tabs) < 4 {
		t.Fatalf("found %d mode tabs in the markup; this app has six. The scan is broken, so every "+
			"README path below would report as unreachable and the failure would be the scan.", len(tabs))
	}

	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	paths := regexp.MustCompile(`(?:\*\*|\()([A-Z][^*→()]{1,23}) → `).FindAllStringSubmatch(string(readme), -1)
	if len(paths) < 5 {
		t.Fatalf("parsed %d navigation paths out of the README; it carries many more. The scan is broken.", len(paths))
	}

	names := make([]string, 0, len(tabs))
	for k := range tabs {
		names = append(names, k)
	}
	sort.Strings(names)

	seen := map[string]bool{}
	for _, m := range paths {
		start := strings.TrimSpace(strings.TrimPrefix(m[1], "("))
		if tabs[start] || seen[start] {
			continue
		}
		// Prose, not navigation: "This page's table → spreadsheet". A tab label is one or two
		// capitalised words, so anything whose second word is lowercase is a sentence fragment.
		// Deliberately loose in that direction — a false positive is a guard nobody trusts.
		if w := strings.Fields(start); len(w) > 1 && strings.ToLower(w[1]) == w[1] {
			continue
		}
		seen[start] = true
		t.Errorf("the README sends the reader to %q, and no tab is called that. The tabs are %v. "+
			"This is the file a new user reads, so a path into a menu that was replaced costs them "+
			"the search before they conclude the feature is gone (/pending 416).", start, names)
	}
}

// /pending 417 — an ADR whose rule the code reversed must say so, and every ADR must be indexed.
//
// ADR-027 said *"a step is ticked only where Nib can observe it"*. `web/app.js` ticks by hand
// (`manualSteps`), argues the change well in its own heading, and shipped — with no superseding
// ADR, against this repo's own law that a new architectural decision gets one in the same
// change. `web/index.html` still carried the old rule as user-facing copy. Two files stating a
// rule the third had abandoned, and nothing could tell.
//
// **The general check is not written and would be hard**: nothing can compare an ADR's prose to
// behaviour. What IS checkable is the coupling that actually broke — the code that reverses a
// rule and the ADR that states it — plus the index, which is how a superseded ADR gets found at
// all. Both are cheap and both were absent.

func TestSupersededADRsSaySoAndEveryADRIsIndexed(t *testing.T) {
	// Every file that begins with a digit. This read `0*.md`, which stopped seeing ADRs at the hundredth.
	files, err := filepath.Glob(filepath.Join("docs", "adr", "[0-9]*.md"))
	if err != nil || len(files) < 10 {
		t.Fatalf("globbed %d ADRs; this repo has more than ten. The scan is broken, so a clean "+
			"result would mean nothing.", len(files))
	}
	idx, err := os.ReadFile(filepath.Join("docs", "adr", "_index.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		name := filepath.Base(f)
		if !strings.Contains(string(idx), name) {
			t.Errorf("%s is not linked from docs/adr/_index.md. That index is how a reader finds a "+
				"decision, and a superseding ADR nobody can find leaves the superseded one reading "+
				"as current.", name)
		}
	}

	// The coupling that broke: the checklist ticks by hand, so the ADR that forbade it must
	// carry a superseded-by pointer.
	app, err := os.ReadFile(filepath.Join("web", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	ticksByHand := strings.Contains(string(app), "const manualSteps = new Set();")
	adr, err := os.ReadFile(filepath.Join("docs", "adr", "027-the-sign-checklist-ticks-only-what-it-can-see.md"))
	if err != nil {
		t.Fatal(err)
	}
	saysSuperseded := strings.Contains(string(adr), "Superseded in part by")
	if ticksByHand && !saysSuperseded {
		t.Error("web/app.js ticks checklist steps by hand and ADR-027 still states, unqualified, " +
			"that a step is ticked only where Nib can observe it. The code reversed the rule and " +
			"the decision record did not move — which this repo's own law forbids: a new " +
			"architectural decision gets an ADR in the same change (/pending 417).")
	}
	if !ticksByHand && saysSuperseded {
		t.Error("ADR-027 is marked superseded in part but web/app.js no longer ticks by hand — " +
			"the pointer now describes a behaviour that is gone, which is the same defect in the " +
			"other direction")
	}
}

// TestTheHarnessPopulationCountsMatchTheFilesOnDisk compares the test-file count each
// front-end harness declares against the files actually on disk.
//
// Both harnesses already check this themselves and refuse, so this looks redundant, and it
// is not: they check it AFTER printing their totals. A run read as `./build/jsdomtest.sh |
// tail` shows `# fail 0` with the refusal scrolled past the window, and `$?` belongs to
// `tail` rather than to the harness — so the refusal is invisible in exactly the way a
// person actually reads these. Both counts went stale that way and stayed stale for twenty
// versions: tier 2's from v1.128.66 (editfit.test.mjs) and tier 3's from v1.128.67
// (test/ui/editfit.test.mjs), with a third file, snapchoices.test.mjs, added past an
// already-red guard at v1.128.77. Tier 1 is the tier nothing pipes and the tier that runs
// where 2 and 3 skip, which is the whole reason the count is also asserted here.
func TestTheHarnessPopulationCountsMatchTheFilesOnDisk(t *testing.T) {
	for _, h := range []struct{ script, decl, dir string }{
		{"build/jsdomtest.sh", "Nib_expect_files", "test/jsdom"},
		{"build/uirepro.sh", "expect_files", "test/ui"},
	} {
		body, err := os.ReadFile(h.script)
		if err != nil {
			t.Fatalf("%s: %v", h.script, err)
		}
		m := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(h.decl) + `=(\d+)$`).FindSubmatch(body)
		if m == nil {
			t.Errorf("%s declares no %s= line, so nothing pins how many test files it expects to run",
				h.script, h.decl)
			continue
		}
		declared, err := strconv.Atoi(string(m[1]))
		if err != nil {
			t.Fatalf("%s: %s=%q: %v", h.script, h.decl, m[1], err)
		}
		ents, err := os.ReadDir(h.dir)
		if err != nil {
			t.Fatalf("%s: %v", h.dir, err)
		}
		found := 0
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".test.mjs") {
				found++
			}
		}
		// The stimulus floor. A directory that reads as empty — renamed, moved, or a
		// suffix convention that changed — would otherwise make this guard agree with a
		// harness declaring zero, which is the shape it exists to refuse.
		if found == 0 {
			t.Errorf("%s holds no *.test.mjs files at all, so %s cannot be checked against anything",
				h.dir, h.decl)
			continue
		}
		if declared != found {
			t.Errorf("%s declares %s=%d but %s holds %d *.test.mjs files — the harness will refuse, "+
				"and it refuses AFTER printing its totals, so a piped run reads as green. Update the "+
				"declaration in the same commit that adds or drops the file",
				h.script, h.decl, declared, h.dir, found)
		}
	}
}

// TestEveryReplayableLedgerRowNamesAFileThatExists — the ledger's token is what a human types.
//
// `./build/redproof.sh <name>` resolves `<name>` against `test/redproofs/<name>.sh`, and the name a
// human reads is the leading backtick token of a row in `docs/red-proofs.md`. **Nothing made the two
// agree**, and four rows drifted: the ledger said `no-orphan-page-condition` where the file was
// `subset-carry-no-orphan-page-condition`, and three more like it. Every one answered
// `FAIL: no red proof named …`.
//
// **Why no existing check caught it.** `TestVerifyContractIsTrue` counts files, `:423` buckets them
// per tier, and `redproofstale_test.go` re-applies the patches — every one of them globs the
// filesystem and none reads a row's token. `redproof.sh --all` globs too, so the standing sweep is
// unaffected and the failure reaches only a human re-recording ONE row, which is exactly when the
// ledger is being trusted most.
//
// **The discriminator is the check column, not the token's shape.** A ledger row's leading backtick
// is often a code identifier or a CLI flag — `check`, `watch`, `observation`, `-h`, `--out-dir`,
// `same-site` — and those rows describe a defect without being replayable. A row is replayable when
// its CHECK column carries a runnable command, and only those rows owe a file. Measured when this
// was written: 74 replayable rows of which 4 were dead, and zero false positives.
func TestEveryReplayableLedgerRowNamesAFileThatExists(t *testing.T) {
	// A row whose leading token is not a proof name AND whose check column happens to look
	// runnable. Each needs a reason, because an unexplained exemption is how a guard stops
	// describing the set.
	// **Empty, and that is the finding rather than an oversight.** It held one entry, for
	// `the-undo-button-cannot-see-drawings`, on the stated ground that "no patch was ever captured"
	// — which was a misdiagnosis. That row was RETIRED: the Undo button left the toolbar, so it
	// described a control the product no longer has, and no patch could ever be written for it
	// (/pending 538, closed as overturned). Marking the row retired in its own cell rather than only
	// in the prose below it makes the exemption unnecessary — the check column is no longer a
	// runnable command, so the scan does not reach it.
	//
	// Kept as a map rather than deleted: the next genuinely-not-replayable row wants a reason
	// beside it, and an exemption mechanism added under pressure is one added without one.
	notReplayable := map[string]string{}

	body, err := os.ReadFile(filepath.Join("docs", "red-proofs.md"))
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile("^\\| `([a-z0-9][a-z0-9-]*)`")
	runnable := regexp.MustCompile(`go test|node --test|\.test\.mjs|build/`)

	replayable, dead := 0, 0
	for _, line := range strings.Split(string(body), "\n") {
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "| "), "|")
		if len(cells) < 2 {
			continue
		}
		m := row.FindStringSubmatch(line)
		if m == nil || !runnable.MatchString(cells[1]) {
			continue
		}
		name := m[1]
		if why, ok := notReplayable[name]; ok {
			if _, err := os.Stat(filepath.Join("test", "redproofs", name+".sh")); err == nil {
				t.Errorf("%q is listed as not replayable (%s) and test/redproofs/%s.sh now exists — "+
					"remove the exemption", name, why, name)
			}
			continue
		}
		replayable++
		if _, err := os.Stat(filepath.Join("test", "redproofs", name+".sh")); err != nil {
			dead++
			t.Errorf("docs/red-proofs.md names the replayable proof %q, and test/redproofs/%s.sh does "+
				"not exist. `./build/redproof.sh %s` answers \"no red proof named\" — the row is "+
				"unreplayable by the one name a reader is given.", name, name, name)
		}
	}
	// The scan must have reached the rows, or finding no dead token says nothing. The floor is
	// deliberately well below the measured 74: it guards against the scan breaking, not against
	// the ledger growing.
	if replayable < 50 {
		t.Fatalf("the scan found %d replayable row(s) in docs/red-proofs.md; it found 74 when this "+
			"guard was written, so the row parse is broken and a clean result would mean nothing",
			replayable)
	}
	_ = dead
}

// TestEveryReplayableRowIsNamedInTheLedger — the other direction (/pending 637, 700).
//
// The guard above asks whether every name the ledger gives has a file. Nothing asked whether every
// file has a name in the ledger, and fifty-five rows were recorded as a `.sh` + `.patch` pair with
// no mention in `docs/red-proofs.md` at all — a reader of the ledger could not know they existed, and
// the tests they prove were listed as unrecorded in the backlog. A name counts when it appears as a
// backtick token anywhere in the file, which is how every table and prose row writes one.
func TestEveryReplayableRowIsNamedInTheLedger(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("docs", "red-proofs.md"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := filepath.Glob(filepath.Join("test", "redproofs", "*.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 100 {
		t.Fatalf("setup: only %d replayable row(s) found — the glob is not reading test/redproofs", len(rows))
	}
	for _, r := range rows {
		name := strings.TrimSuffix(filepath.Base(r), ".sh")
		if !bytes.Contains(body, []byte("`"+name+"`")) {
			t.Errorf("test/redproofs/%s.sh is a replayable row that docs/red-proofs.md never names — "+
				"add a row naming `%s` (the defect, the check, what it said), or a reader of the ledger "+
				"cannot know the proof exists", name, name)
		}
	}
}

// TestTheLedgerStatesNoCurrentReplayCount — /pending 651.
//
// The ledger's preamble said "Nineteen rows are replayable" and "the set is now 117" while the
// directory held 487, in the paragraph that argues a count in prose beside a growing set is the
// statement nobody updates. The count lives in `const recorded` above; the preamble (everything before
// the first `---`) may describe the set but never number it. A sentence that says "replayable" and
// carries a number — digits, or a number written out — is refused.
func TestTheLedgerStatesNoCurrentReplayCount(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("docs", "red-proofs.md"))
	if err != nil {
		t.Fatal(err)
	}
	pre, _, ok := strings.Cut(string(body), "\n---\n")
	if !ok || !strings.Contains(pre, "redproof.sh") {
		t.Fatal("setup: docs/red-proofs.md has no preamble ending in `---` that describes the replay set")
	}
	number := regexp.MustCompile(`(?i)\b(\d+|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|` +
		`thirteen|fourteen|fifteen|sixteen|seventeen|eighteen|nineteen|twenty|thirty|forty|fifty|sixty|` +
		`seventy|eighty|ninety|hundred)\b`)
	sentences := regexp.MustCompile(`[.!?]\s+`).Split(strings.Join(strings.Fields(pre), " "), -1)
	var checked int
	for _, s := range sentences {
		if !strings.Contains(strings.ToLower(s), "replayable") {
			continue
		}
		checked++
		if n := number.FindString(s); n != "" {
			t.Errorf("docs/red-proofs.md's preamble numbers the replay set (%q in %q) — the count is "+
				"`const recorded` in verify_test.go; ask ./build/redproof.sh rather than restate it", n, s)
		}
	}
	if checked == 0 {
		t.Fatal("setup: no preamble sentence mentions the replayable rows, so this guard read nothing")
	}
}

// TestPackageShipsTheLicenceAndNotices — MPL-2.0 §3.2 for a `.deb`-only recipient.
//
// `build/nfpm.yaml` installs `LICENSE` to `/usr/share/doc/nib/copyright` and
// `THIRD-PARTY-NOTICES.md` beside it, and for someone who received nib as a package and never sees
// this repository, those two files are the whole of the attribution. **Nothing asserted them**:
// `embed_test.go:42` asserts both are embedded in the BINARY and `notices_test.go` that the notices
// are current — neither says the package ships them, which is a different property with a different
// failure mode.
//
// **The src→dst PAIR is asserted, not the destination string.** A destination that survives while its
// source is renamed away is a stanza nfpm cannot build, and a destination alone would also be
// satisfied by the path appearing in a comment. Comment lines are stripped first for the reason
// `TestPackageDeclaresABrowser` records two functions up: deleting that test's stanza left the
// explanatory paragraph behind and the check went on passing.
func TestPackageShipsTheLicenceAndNotices(t *testing.T) {
	spec, err := os.ReadFile(filepath.Join("build", "nfpm.yaml"))
	if err != nil {
		t.Fatalf("the package spec is missing: %v", err)
	}
	var live []string
	for _, line := range strings.Split(string(spec), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			live = append(live, strings.TrimSpace(line))
		}
	}

	// Walk the stanzas: a `- src:` opens one and the following `dst:` closes the pair.
	pairs := map[string]string{}
	src := ""
	for _, line := range live {
		switch {
		case strings.HasPrefix(line, "- src:"):
			src = strings.TrimSpace(strings.TrimPrefix(line, "- src:"))
		case strings.HasPrefix(line, "dst:") && src != "":
			pairs[src] = strings.TrimSpace(strings.TrimPrefix(line, "dst:"))
			src = ""
		}
	}
	if len(pairs) < 3 {
		t.Fatalf("parsed %d src/dst pair(s) from build/nfpm.yaml; the file declares several, so the "+
			"parse is broken and finding a missing one would mean nothing", len(pairs))
	}

	for _, want := range []struct{ src, dst, why string }{
		{"LICENSE", "/usr/share/doc/nib/copyright",
			"the AGPLv3 text itself — a recipient who installed the .deb and never saw this repository has no other copy"},
		{"THIRD-PARTY-NOTICES.md", "/usr/share/doc/nib/THIRD-PARTY-NOTICES.md",
			"third-party attribution; MPL-2.0 §3.2 requires it to travel with the binary"},
	} {
		got, ok := pairs[want.src]
		if !ok {
			t.Errorf("build/nfpm.yaml no longer installs %s — %s", want.src, want.why)
			continue
		}
		if got != want.dst {
			t.Errorf("build/nfpm.yaml installs %s to %q, want %q — %s", want.src, got, want.dst, want.why)
		}
	}
}

// The README's list of what Nib opens is the format table's (PLAN-import-export P06.S01 / Y15): every
// extension of every row appears, as `.ext`, in the section that lists them. A row added without the README
// naming it fails here. The stimulus is the scan finding the section and a non-empty table.
func TestREADMENamesEveryExtensionTheFormatTableOpens(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	at := strings.Index(readme, "### Open an office or Markdown document")
	if at == -1 {
		t.Fatal("the README no longer has the section this checks")
	}
	sec := readme[at:]
	if end := strings.Index(sec[4:], "\n### "); end != -1 {
		sec = sec[:end+4]
	}
	rows := pdfops.Formats()
	if len(rows) < 20 {
		t.Fatalf("the format table has %d rows: the scan is not reading it", len(rows))
	}
	intro := sec
	if i := strings.Index(intro, "**imported**"); i != -1 {
		intro = intro[:i]
	}
	for _, f := range rows {
		for _, e := range f.Exts {
			if !strings.Contains(intro, "."+e) {
				t.Errorf("the README's opening list does not name .%s (%s)", e, f.Key)
			}
		}
	}
}

// TestTheShapeDrawnMathsInstrumentIsInNoTier — PLAN-pdf-maths P05.S01: build/vectormaths.sh reads other people's books
// from a local list, so nothing that runs a tier names it, and its Go test skips unless its list is named.
func TestTheShapeDrawnMathsInstrumentIsInNoTier(t *testing.T) {
	const script = "build/vectormaths.sh"
	info, err := os.Stat(script)
	if err != nil {
		t.Fatalf("%s is gone: %v", script, err)
	}
	if info.Mode()&0o111 == 0 {
		t.Errorf("%s is not executable (mode %v)", script, info.Mode())
	}
	scanned := 0
	for _, root := range []string{"build", "test"} {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			if d.IsDir() || p == script {
				return nil
			}
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return rerr
			}
			scanned++
			if bytes.Contains(b, []byte("vectormaths.sh")) || bytes.Contains(b, []byte("TestVectorMathsCorpus")) {
				t.Errorf("%s names the shape-drawn maths instrument; it is in no tier", p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"Makefile", "build.sh"} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if bytes.Contains(b, []byte("vectormaths")) || bytes.Contains(b, []byte("TestVectorMathsCorpus")) {
			t.Errorf("%s names the shape-drawn maths instrument; it is in no tier", p)
		}
	}
	if scanned < 20 {
		t.Errorf("scanned %d files under build/ and test/; this guard is reading the wrong tree", scanned)
	}
	src, err := os.ReadFile("internal/pdfops/vectormaths_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`list := os\.Getenv\("NIB_VECTORMATHS_LIST"\)\s+if list == "" \{\s+t\.Skip\(`).Match(src) {
		t.Error("TestVectorMathsCorpus no longer skips when NIB_VECTORMATHS_LIST is unset, so `go test ./...` would run it")
	}
}

// TestTheMathsCorpusInstrumentIsInNoTier — PLAN-pdf-maths P03.S01's hostile-sources pin, by name: build/mathcorpus.sh
// fetches other people's TeX from the network and compiles it, so nothing that runs a tier (the Makefile, build.sh, any
// harness under build/ or test/) may call it, and its Go test must skip unless its local list is named. It is an
// instrument somebody runs on purpose, like build/accuracy.sh and build/exportfidelity.sh.
func TestTheMathsCorpusInstrumentIsInNoTier(t *testing.T) {
	const script = "build/mathcorpus.sh"
	info, err := os.Stat(script)
	if err != nil {
		t.Fatalf("%s is gone: %v", script, err)
	}
	if info.Mode()&0o111 == 0 {
		t.Errorf("%s is not executable (mode %v)", script, info.Mode())
	}
	var callers []string
	for _, root := range []string{"build", "test"} {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			if !d.IsDir() && p != script {
				callers = append(callers, p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	callers = append(callers, "Makefile", "build.sh")
	scanned := 0
	for _, p := range callers {
		b, err := os.ReadFile(p)
		if err != nil {
			if p == "Makefile" || p == "build.sh" {
				t.Errorf("%s: %v", p, err)
			}
			continue
		}
		scanned++
		// "TestMathCorpus" is also the prefix of TestMathCorpusEpubs, the EPUB half, so this names both.
		if bytes.Contains(b, []byte("mathcorpus.sh")) || bytes.Contains(b, []byte("TestMathCorpus")) {
			t.Errorf("%s names the maths corpus instrument; it is in no tier (it fetches and compiles untrusted sources)", p)
		}
	}
	if scanned < 20 {
		t.Errorf("scanned %d files under build/ and test/; this guard is reading the wrong tree", scanned)
	}
	src, err := os.ReadFile("internal/pdfops/mathcorpus_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`list := os\.Getenv\("NIB_MATHCORPUS_LIST"\)\s+if list == "" \{\s+t\.Skip\(`).Match(src) {
		t.Error("TestMathCorpus no longer skips when NIB_MATHCORPUS_LIST is unset, so `go test ./...` would run it")
	}
	// The EPUB half reads the scored builds and runs the validator over them: it too runs only when the script names it.
	epubSrc, err := os.ReadFile("internal/docwrite/epub/mathcorpus_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`func TestMathCorpusEpubs\(t \*testing\.T\) \{\s+inputs := os\.Getenv\("NIB_MATHCORPUS_EPUBS"\)\s+if inputs == "" \{\s+t\.Skip\(`).Match(epubSrc) {
		t.Error("TestMathCorpusEpubs no longer skips when NIB_MATHCORPUS_EPUBS is unset, so `go test ./...` would run it")
	}
}

// TestTheMathsCorpusWithoutItsTeXTreeIsNotRun — build pin A7: the corpus builds with the instrument's own TeX tree
// (cm-super, lm, revtex; build/mathcorpus.sh's header), because without it the EC text face is a Type 3 bitmap Nib cannot read
// and the verdict would score the machine, not the detector. A tree that is missing, or lacks a file a build reads, is
// NOT RUN, named, exit non-zero — before any fetch or build, so this runs with neither the network nor TeX.
func TestTheMathsCorpusWithoutItsTeXTreeIsNotRun(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "list.txt")
	if err := os.WriteFile(list, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(dir, "partial")
	if err := os.MkdirAll(filepath.Join(partial, "tex", "latex", "lm"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{".nib-texmf", "tex/latex/lm/lmodern.sty"} {
		if err := os.WriteFile(filepath.Join(partial, f), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ name, tree, names string }{
		{"no tree", filepath.Join(dir, "absent"), ".nib-texmf is missing"},
		{"no lm map", partial, "fonts/map/dvips/lm/lm.map is missing"},
	} {
		cmd := exec.Command("./build/mathcorpus.sh")
		cmd.Env = append(os.Environ(), "NIB_MATHCORPUS_LIST="+list, "NIB_MATHCORPUS_DIR="+filepath.Join(dir, "corpus"),
			"NIB_MATHCORPUS_TEXMF="+c.tree)
		out, err := cmd.CombinedOutput()
		// NOT RUN is exit 3 at every door the script has (code review 2026-12-08, I15), never 1 or 2.
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 3 {
			t.Errorf("%s: the script exited %v without its TeX tree, want 3 (NOT RUN):\n%s", c.name, err, out)
		}
		if !strings.Contains(string(out), "MATHCORPUS verdict=NOT-RUN no TeX tree at "+c.tree) ||
			!strings.Contains(string(out), c.names) {
			t.Errorf("%s: output does not name the missing tree and file %q:\n%s", c.name, c.names, out)
		}
		if n := strings.Count(string(out), "MATHCORPUS verdict="); n != 1 || strings.Contains(string(out), "MATHCORPUS fetch:") {
			t.Errorf("%s: %d verdict lines; the script went on past its missing TeX tree:\n%s", c.name, n, out)
		}
	}
}
