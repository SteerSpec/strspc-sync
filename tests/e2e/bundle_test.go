//go:build e2e

package e2e

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-sync/internal/config"
	gh "github.com/SteerSpec/strspc-sync/internal/github"
	"github.com/SteerSpec/strspc-sync/internal/hash"
	"github.com/SteerSpec/strspc-sync/tests/e2e/harness"
)

// Repo mode (sync.pr-grouping: repo, SYNCCFG-031): sync-basic on CLAUDE.md plus two marker templates sharing one
// file, each managing its own section, all delivered to strspc-e2e-public in one PR.
const (
	bundleRepo       = harness.RepoPublic
	bundleDest       = ".steerspec-e2e/bundle.md"
	bundleAName      = "bundle-a"
	bundleBName      = "bundle-b"
	bundleASrcPath   = "templates/e2e-bundle-a.md"
	bundleBSrcPath   = "templates/e2e-bundle-b.md"
	bundleBumped     = "1.1.0"
	bundleTitleOfAll = config.DefaultPRTitlePrefix + ": update 3 templates"
)

// bundleSection is a marker template source managing one section.
func bundleSection(section, text string) []byte {
	return []byte("<!-- STEERSPEC:BEGIN:" + section + " -->\n" + text + "\n<!-- STEERSPEC:END:" + section + " -->\n")
}

// bundleBranchFor is the branch SYNCPR-008 specifies for a repo-mode PR carrying entries ("<template-id>@<version>"):
// steerspec-sync/repo/ and the first 8 hex characters of the BLAKE3 hash of the entries, sorted bytewise and joined
// by "\n".
func bundleBranchFor(entries ...string) string {
	sorted := slices.Sorted(slices.Values(entries))
	sum := strings.TrimPrefix(hash.HashString(strings.Join(sorted, "\n")), "b3_")
	return harness.BundleBranchPrefix + sum[:8]
}

// bundleEnv holds what the repo-mode scenario compares against.
type bundleEnv struct {
	env      *harness.Env
	ids      []string // run-scoped ids of sync-basic, bundle-a and bundle-b, in config order
	existing []byte   // bundleDest on the default branch before sync
}

// setupBundle seeds the sources and the shared destination and switches the run config to repo mode with exactly the
// three bundle templates. sync-basic gets a run-scoped e2e_marker, so a CLAUDE.md left by a killed run can never make
// it look already deployed.
func setupBundle(t *testing.T, env *harness.Env) *bundleEnv {
	t.Helper()
	seedSources(t, env)
	mcWriteAndWait(t, env, harness.RepoCentral, bundleASrcPath, bundleSection("e2e-bundle-a", "BUNDLE-A: v1."))
	mcWriteAndWait(t, env, harness.RepoCentral, bundleBSrcPath, bundleSection("e2e-bundle-b", "BUNDLE-B: v1."))
	existing := []byte("# Bundle file\n\nREPO-OWNED: kept by every template.\n")
	mcWriteAndWait(t, env, bundleRepo, bundleDest, existing)

	basicID := env.TemplateID(basicTemplateShortName)
	marker := func(name, src string) config.TemplateConfig {
		return config.TemplateConfig{
			ID: env.TemplateID(name), Version: syncVersion, Type: "custom", Strategy: "marker",
			Source: src, Destination: bundleDest,
		}
	}
	editConfig(t, env, func(cfg *config.SyncConfig) {
		cfg.Sync.PRGrouping = config.PRGroupingRepo
		var basic *config.TemplateConfig
		for i := range cfg.Templates {
			if cfg.Templates[i].ID == basicID {
				basic = &cfg.Templates[i]
			}
		}
		if basic == nil {
			t.Fatalf("template %s not in run config", basicID)
		}
		if basic.Variables == nil {
			basic.Variables = map[string]string{}
		}
		basic.Variables["e2e_marker"] = "bundle-" + env.RunID
		cfg.Templates = []config.TemplateConfig{*basic, marker(bundleAName, bundleASrcPath), marker(bundleBName, bundleBSrcPath)}
	})
	return &bundleEnv{
		env:      env,
		ids:      []string{basicID, env.TemplateID(bundleAName), env.TemplateID(bundleBName)},
		existing: existing,
	}
}

// run syncs the bundle templates to bundleRepo only and requires the run to succeed with one result per template.
func (b *bundleEnv) run(t *testing.T, extra ...string) *harness.Result {
	t.Helper()
	res := b.env.Run(t, "sync", append([]string{"--target-filter", b.env.Org + "/" + bundleRepo}, extra...)...)
	requireSyncOK(t, res)
	if len(res.Sync.RepoResults) != len(b.ids) {
		t.Fatalf("%d results, want %d: %+v", len(res.Sync.RepoResults), len(b.ids), res.Sync.RepoResults)
	}
	return res
}

// requireResults checks that every template's result has status and PR number pr (any PR when pr is 0), and
// returns that PR number.
func (b *bundleEnv) requireResults(t *testing.T, res *harness.Result, status string, pr int) int {
	t.Helper()
	for _, id := range b.ids {
		rr, ok := res.RepoResultFor(bundleRepo, id)
		if !ok {
			t.Fatalf("no result for %s: %+v", id, res.Sync.RepoResults)
		}
		if pr == 0 {
			pr = rr.PRNumber
		}
		if rr.Status != status || rr.Error != "" || rr.PRNumber != pr || pr == 0 {
			t.Fatalf("%s: status=%q error=%q pr=%d, want %s on #%d", id, rr.Status, rr.Error, rr.PRNumber, status, pr)
		}
	}
	return pr
}

// onlyBundle returns the single open repo-mode PR of bundleRepo, failing t unless there is exactly one, and checks
// that no per-template PR of the run is open beside it.
func (b *bundleEnv) onlyBundle(t *testing.T) *gh.PullRequest {
	t.Helper()
	prs := b.env.PRsWithPrefix(t, bundleRepo, harness.BundleBranchPrefix)
	if len(prs) != 1 {
		t.Fatalf("%d open bundle PRs in %s, want 1", len(prs), bundleRepo)
	}
	if per := b.env.PRsWithPrefix(t, bundleRepo, b.env.BranchPrefix()); len(per) != 0 {
		t.Errorf("%d per-template PRs open beside the bundle, want 0", len(per))
	}
	return prs[0]
}

// requireContent checks both files on the PR branch against an in-process render: CLAUDE.md from sync-basic, and the
// shared file from bundle-a rendered onto the default branch's content, then bundle-b onto that.
func (b *bundleEnv) requireContent(t *testing.T, pr *gh.PullRequest, srcA, srcB []byte) {
	t.Helper()
	env := b.env
	wantBasic := renderTemplate(t, env, bundleRepo, basicTemplateShortName, fixture(t, "templates/basic.mustache"), nil)
	if got := env.ReadFileAt(t, bundleRepo, basicDestination, pr.Head); !bytes.Equal(got, wantBasic) {
		t.Errorf("%s on %s:\n got: %q\nwant: %q", basicDestination, pr.Head, got, wantBasic)
	}
	afterA := renderTemplate(t, env, bundleRepo, bundleAName, srcA, b.existing)
	wantShared := renderTemplate(t, env, bundleRepo, bundleBName, srcB, afterA)
	got := env.ReadFileAt(t, bundleRepo, bundleDest, pr.Head)
	if !bytes.Equal(got, wantShared) {
		t.Errorf("%s on %s:\n got: %q\nwant: %q", bundleDest, pr.Head, got, wantShared)
	}
	containsAll(t, bundleDest, string(got), "REPO-OWNED: kept by every template.",
		"<!-- STEERSPEC:BEGIN:e2e-bundle-a -->", "<!-- STEERSPEC:BEGIN:e2e-bundle-b -->")
}

// requireBodySections checks that the PR body has exactly one "### `<template-id>`" section per template and no
// other "###" section (SYNCPR-011).
func (b *bundleEnv) requireBodySections(t *testing.T, body string) {
	t.Helper()
	var headings []string
	for line := range strings.Lines(body) {
		if h, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "### "); ok {
			headings = append(headings, h)
		}
	}
	want := make([]string, len(b.ids))
	for i, id := range b.ids {
		want[i] = "`" + id + "`"
	}
	if !slices.Equal(slices.Sorted(slices.Values(headings)), slices.Sorted(slices.Values(want))) {
		t.Errorf("body sections = %q, want exactly one per template: %q", headings, want)
	}
}

// requireCommits checks that PR number has exactly want commits, all verified.
func (b *bundleEnv) requireCommits(t *testing.T, number, want int) {
	t.Helper()
	commits := b.env.PRCommits(t, bundleRepo, number)
	if len(commits) != want {
		t.Errorf("PR #%d has %d commits, want %d", number, len(commits), want)
	}
	for _, c := range commits {
		if !c.Verified {
			t.Errorf("PR #%d: commit %s is unsigned: %s", number, c.SHA, c.Reason)
		}
	}
}

// requireState checks that the deployment state records PR number, open, for every template, at the given versions.
func (b *bundleEnv) requireState(t *testing.T, number int, versions ...string) {
	t.Helper()
	ds := b.env.ReadState(t)
	for i, id := range b.ids {
		ts := ds.GetTemplateState(b.env.Org+"/"+bundleRepo, id)
		if ts == nil || ts.PRNumber != number || ts.PRStatus != "open" || ts.Version != versions[i] {
			t.Errorf("%s: state = %+v, want PR #%d open at %s", id, ts, number, versions[i])
		}
	}
}

// TestSyncRepoModeBundle: with sync.pr-grouping: repo, a forced sync opens one PR carrying all three templates in one
// verified commit (SYNCPR-008, SYNCPR-011); a plain rerun touches nothing; a same-version template edit adds one
// commit to that PR (SYNCPR-009); a version bump opens a new bundle carrying all three and closes the old one
// (SYNCPR-010).
func TestSyncRepoModeBundle(t *testing.T) {
	env := harness.New(t)
	b := setupBundle(t, env)
	srcA, srcB := bundleSection("e2e-bundle-a", "BUNDLE-A: v1."), bundleSection("e2e-bundle-b", "BUNDLE-B: v1.")
	v1 := []string{syncVersion, syncVersion, syncVersion}
	entries := func(versions []string) []string {
		out := make([]string, len(b.ids))
		for i, id := range b.ids {
			out[i] = id + "@" + versions[i]
		}
		return out
	}

	// One PR, one commit, every template.
	res := b.run(t, "--force")
	if res.Sync.PRsCreated != 1 || res.Sync.PRsUpdated != 0 {
		t.Fatalf("created=%d updated=%d, want 1/0: %+v", res.Sync.PRsCreated, res.Sync.PRsUpdated, res.Sync.RepoResults)
	}
	first := b.requireResults(t, res, "created", 0)
	pr := b.onlyBundle(t)
	if want := bundleBranchFor(entries(v1)...); pr.Number != first || pr.Head != want {
		t.Fatalf("bundle PR #%d on %s, want #%d on %s", pr.Number, pr.Head, first, want)
	}
	if pr.Title != bundleTitleOfAll {
		t.Errorf("title = %q, want %q", pr.Title, bundleTitleOfAll)
	}
	containsAll(t, "bundle PR body", pr.Body, "Updates 3 templates in this repository.")
	b.requireBodySections(t, pr.Body)
	b.requireContent(t, pr, srcA, srcB)
	b.requireCommits(t, first, 1)
	b.requireState(t, first, v1...)

	// Nothing new: the bundle is skipped as a whole.
	res = b.run(t)
	if res.Sync.PRsCreated != 0 || res.Sync.PRsUpdated != 0 {
		t.Errorf("rerun: created=%d updated=%d, want 0/0", res.Sync.PRsCreated, res.Sync.PRsUpdated)
	}
	b.requireResults(t, res, "skipped", first)
	b.requireCommits(t, first, 1)

	// Same versions, new content: one more commit on the same PR.
	srcA = bundleSection("e2e-bundle-a", "BUNDLE-A: v1, revised.")
	mcWriteAndWait(t, env, harness.RepoCentral, bundleASrcPath, srcA)
	res = b.run(t)
	if res.Sync.PRsCreated != 0 || res.Sync.PRsUpdated != 1 {
		t.Errorf("edit: created=%d updated=%d, want 0/1", res.Sync.PRsCreated, res.Sync.PRsUpdated)
	}
	b.requireResults(t, res, "updated", first)
	pr = b.onlyBundle(t)
	if pr.Number != first {
		t.Fatalf("after the edit the open bundle is #%d, want #%d", pr.Number, first)
	}
	b.requireContent(t, pr, srcA, srcB)
	b.requireCommits(t, first, 2)
	b.requireState(t, first, v1...)

	// A version bump: a new bundle carrying all three templates replaces the old one.
	srcB = bundleSection("e2e-bundle-b", "BUNDLE-B: v1.1.")
	mcWriteAndWait(t, env, harness.RepoCentral, bundleBSrcPath, srcB)
	setTemplate(t, env, bundleBName, func(tm *config.TemplateConfig) { tm.Version = bundleBumped })
	v2 := []string{syncVersion, syncVersion, bundleBumped}
	res = b.run(t)
	if res.Sync.PRsCreated != 1 {
		t.Errorf("bump: created=%d, want 1: %+v", res.Sync.PRsCreated, res.Sync.RepoResults)
	}
	second := b.requireResults(t, res, "created", 0)
	pr = b.onlyBundle(t)
	if want := bundleBranchFor(entries(v2)...); second == first || pr.Number != second || pr.Head != want {
		t.Fatalf("bundle PR #%d on %s, want a PR other than #%d on %s", pr.Number, pr.Head, first, want)
	}
	containsAll(t, "bumped bundle PR body", pr.Body, "| New version | `"+bundleBumped+"` |")
	b.requireBodySections(t, pr.Body)
	b.requireContent(t, pr, srcA, srcB)
	b.requireCommits(t, second, 1)
	b.requireState(t, second, v2...)

	closed := false
	for _, c := range env.PRsWithPrefixState(t, bundleRepo, "closed", harness.BundleBranchPrefix) {
		if c.Number == first {
			closed = !c.Merged
		}
	}
	if !closed {
		t.Errorf("old bundle PR #%d is not closed without merging", first)
	}
}
