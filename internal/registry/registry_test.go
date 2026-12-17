package registry

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-sync/internal/config"
	sslog "github.com/SteerSpec/strspc-sync/internal/log"
)

type mockLister struct {
	orgRepos   map[string][]*ResolvedRepo
	topicRepos map[string][]*ResolvedRepo
	topicCalls []string
}

func (m *mockLister) ListByOrg(_ context.Context, org string) ([]*ResolvedRepo, error) {
	return m.orgRepos[org], nil
}

// topicCalls records the (topic, org) pairs Resolve asked for, so tests can
// assert the search is org-qualified rather than global.
func (m *mockLister) ListByTopic(_ context.Context, topic, org string) ([]*ResolvedRepo, error) {
	m.topicCalls = append(m.topicCalls, topic+"/"+org)
	return m.topicRepos[topic], nil
}

func newMockLister() *mockLister {
	return &mockLister{
		orgRepos: map[string][]*ResolvedRepo{
			"acme-corp": {
				{Owner: "acme-corp", Name: "api", FullName: "acme-corp/api", DefaultBranch: "main"},
				{Owner: "acme-corp", Name: "frontend", FullName: "acme-corp/frontend", DefaultBranch: "main"},
				{Owner: "acme-corp", Name: "archived-old", FullName: "acme-corp/archived-old", DefaultBranch: "main"},
				{Owner: "acme-corp", Name: ".github", FullName: "acme-corp/.github", DefaultBranch: "main"},
			},
		},
		topicRepos: map[string][]*ResolvedRepo{
			// A real search can only return what the token can see. The
			// out-of-scope entry stands in for a repo in someone else's org
			// carrying the same topic — the case that made GH #41 dangerous.
			"claude-managed": {
				{Owner: "acme-corp", Name: "tooling", FullName: "acme-corp/tooling", DefaultBranch: "main", Topics: []string{"claude-managed"}},
				{Owner: "other-org", Name: "tool", FullName: "other-org/tool", DefaultBranch: "main", Topics: []string{"claude-managed"}},
			},
		},
	}
}

func TestResolveGlobPattern(t *testing.T) {
	reg := New(newMockLister())

	targets := config.TargetsConfig{
		Include: []string{"acme-corp/*"},
	}

	results, err := reg.Resolve(context.Background(), targets)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(results) != 4 {
		t.Fatalf("expected 4 repos, got %d", len(results))
	}
}

func TestResolveExclusion(t *testing.T) {
	reg := New(newMockLister())

	targets := config.TargetsConfig{
		Include: []string{"acme-corp/*"},
		Exclude: []string{"acme-corp/archived-*", "acme-corp/.github"},
	}

	results, err := reg.Resolve(context.Background(), targets)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(results) != 2 {
		t.Fatalf("expected 2 repos, got %d", len(results))
	}

	for _, r := range results {
		if r.Repo == "acme-corp/archived-old" || r.Repo == "acme-corp/.github" {
			t.Errorf("excluded repo %q should not be in results", r.Repo)
		}
	}
}

func TestResolveTopics(t *testing.T) {
	lister := newMockLister()
	reg := New(lister)

	targets := config.TargetsConfig{
		Include: []string{"acme-corp/api"},
		Topics:  []string{"claude-managed"},
	}

	results, err := reg.Resolve(context.Background(), targets)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := make(map[string]bool, len(results))
	for _, r := range results {
		got[r.Repo] = true
	}

	// The in-scope topic hit joins the include match.
	if !got["acme-corp/tooling"] {
		t.Errorf("expected acme-corp/tooling from the topic search, got %v", got)
	}
	if !got["acme-corp/api"] {
		t.Errorf("expected acme-corp/api from the include pattern, got %v", got)
	}
	// The out-of-scope hit must not survive. Before GH #41 was fixed it did,
	// and sync would have opened PRs in an org the config never named.
	if got["other-org/tool"] {
		t.Errorf("out-of-scope repo other-org/tool was resolved as a target: %v", got)
	}
	if len(results) != 2 {
		t.Errorf("expected exactly 2 targets, got %d: %v", len(results), got)
	}
}

// The org qualifier is what makes the remote do the filtering; without it the
// search is global and we would be relying entirely on the local owner check.
func TestResolveTopicsQueriesPerOrg(t *testing.T) {
	lister := newMockLister()
	reg := New(lister)

	targets := config.TargetsConfig{
		Include: []string{"acme-corp/*", "beta-inc/*"},
		Topics:  []string{"claude-managed"},
	}

	if _, err := reg.Resolve(context.Background(), targets); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []string{"claude-managed/acme-corp", "claude-managed/beta-inc"}
	if len(lister.topicCalls) != len(want) {
		t.Fatalf("expected %d org-scoped topic calls, got %v", len(want), lister.topicCalls)
	}
	for i, w := range want {
		if lister.topicCalls[i] != w {
			t.Errorf("call %d: expected %q, got %q", i, w, lister.topicCalls[i])
		}
	}
}

// Topics with no include yields nothing rather than everything. config.Validate
// rejects an empty include, so this is unreachable from a loaded config, but
// Resolve is public and must fail closed regardless: no topic search runs
// without an org scope, and the empty registry is an error (CMPREG-003).
func TestResolveTopicsWithoutIncludeResolvesNothing(t *testing.T) {
	lister := newMockLister()
	reg := New(lister)

	results, err := reg.Resolve(context.Background(), config.TargetsConfig{
		Topics: []string{"claude-managed"},
	})
	if !errors.Is(err, ErrNoTargets) {
		t.Fatalf("expected ErrNoTargets without an include scope, got %v", err)
	}
	if len(results) != 0 {
		t.Errorf("expected no targets without an include scope, got %v", results)
	}
	if len(lister.topicCalls) != 0 {
		t.Errorf("expected no topic search without an include scope, got %v", lister.topicCalls)
	}
}

// A registry has one or more targets (CMPREG-003): when the patterns, minus the
// exclusions, match no repository, Resolve fails with ErrNoTargets, and the
// message names the token scope and the patterns.
func TestResolveZeroTargetsFails(t *testing.T) {
	for _, tt := range []struct {
		name    string
		targets config.TargetsConfig
	}{
		{"include matches nothing", config.TargetsConfig{Include: []string{"acme-corp/nope-*"}}},
		{"org lists no repositories", config.TargetsConfig{Include: []string{"beta-inc/*"}}},
		{"exclude removes every match", config.TargetsConfig{
			Include: []string{"acme-corp/api"},
			Exclude: []string{"acme-corp/*"},
		}},
		{"topic matches nothing in scope", config.TargetsConfig{
			Include: []string{"acme-corp/nope"},
			Topics:  []string{"unknown-topic"},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			results, err := New(newMockLister()).Resolve(context.Background(), tt.targets)
			if !errors.Is(err, ErrNoTargets) {
				t.Fatalf("expected ErrNoTargets, got results %v, err %v", results, err)
			}
			if results != nil {
				t.Errorf("expected nil results with the error, got %v", results)
			}
			for _, want := range []string{"fine-grained", tt.targets.Include[0]} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not mention %q", err, want)
				}
			}
		})
	}
}

func TestResolveDeduplication(t *testing.T) {
	lister := &mockLister{
		orgRepos: map[string][]*ResolvedRepo{
			"acme-corp": {
				{Owner: "acme-corp", Name: "api", FullName: "acme-corp/api", DefaultBranch: "main"},
			},
		},
		topicRepos: map[string][]*ResolvedRepo{
			"managed": {
				{Owner: "acme-corp", Name: "api", FullName: "acme-corp/api", DefaultBranch: "main"},
			},
		},
	}

	reg := New(lister)
	targets := config.TargetsConfig{
		Include: []string{"acme-corp/*"},
		Topics:  []string{"managed"},
	}

	results, err := reg.Resolve(context.Background(), targets)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(results) != 1 {
		t.Fatalf("expected 1 repo (deduplicated), got %d", len(results))
	}
}

func TestResolveOverrides(t *testing.T) {
	reg := New(newMockLister())

	targets := config.TargetsConfig{
		Include: []string{"acme-corp/*"},
		Exclude: []string{"acme-corp/archived-*", "acme-corp/.github"},
		Overrides: []config.TargetOverride{
			{
				Repo:             "acme-corp/api",
				DefaultBranch:    "develop",
				Variables:        map[string]string{"project_type": "api"},
				ExcludeTemplates: []string{"claude-settings"},
			},
		},
	}

	results, err := reg.Resolve(context.Background(), targets)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var apiTarget *ResolvedTarget
	for i := range results {
		if results[i].Repo == "acme-corp/api" {
			apiTarget = &results[i]
			break
		}
	}

	if apiTarget == nil {
		t.Fatal("acme-corp/api not found in results")
	}
	if apiTarget.DefaultBranch != "develop" {
		t.Errorf("expected develop branch, got %s", apiTarget.DefaultBranch)
	}
	if apiTarget.Variables["project_type"] != "api" {
		t.Errorf("expected project_type=api, got %s", apiTarget.Variables["project_type"])
	}
	if len(apiTarget.ExcludeTemplates) != 1 || apiTarget.ExcludeTemplates[0] != "claude-settings" {
		t.Errorf("expected exclude_templates=[claude-settings], got %v", apiTarget.ExcludeTemplates)
	}
}

// TestResolveOverrideVariablesOnly checks that a target carries only its override's variables: the caller merges
// them over the global and template variables (SYNCCFG-045, SYNCCFG-046), so globals must not be folded in here,
// where they would later beat the template's variables.
func TestResolveOverrideVariablesOnly(t *testing.T) {
	reg := New(newMockLister())

	targets := config.TargetsConfig{
		Include: []string{"acme-corp/*"},
		Exclude: []string{"acme-corp/archived-*", "acme-corp/.github"},
		Overrides: []config.TargetOverride{
			{
				Repo:      "acme-corp/frontend",
				Variables: map[string]string{"default_model": "claude-opus"},
			},
		},
	}

	results, err := reg.Resolve(context.Background(), targets)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, r := range results {
		switch r.Repo {
		case "acme-corp/frontend":
			if len(r.Variables) != 1 || r.Variables["default_model"] != "claude-opus" {
				t.Errorf("frontend: expected only default_model=claude-opus, got %v", r.Variables)
			}
		default:
			if len(r.Variables) != 0 {
				t.Errorf("%s: expected no variables without an override, got %v", r.Repo, r.Variables)
			}
		}
	}
}

// TestResolveWarnsOnUnmatchedOverride checks SYNCCFG-055: an override whose repo is not a target is reported.
func TestResolveWarnsOnUnmatchedOverride(t *testing.T) {
	var buf bytes.Buffer
	sslog.InitTo(&buf, slog.LevelInfo, sslog.FormatText)
	defer sslog.InitTo(os.Stderr, slog.LevelInfo, sslog.FormatText)

	targets := config.TargetsConfig{
		Include: []string{"acme-corp/*"},
		Exclude: []string{"acme-corp/archived-*"},
		Overrides: []config.TargetOverride{
			{Repo: "acme-corp/frontend"},
			{Repo: "acme-corp/frontnd"},
			{Repo: "acme-corp/archived-old"},
		},
	}
	if _, err := New(newMockLister()).Resolve(context.Background(), targets); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out := buf.String()
	for _, repo := range []string{"acme-corp/frontnd", "acme-corp/archived-old"} {
		if !strings.Contains(out, "override matches no target repository") || !strings.Contains(out, "repo="+repo) {
			t.Errorf("expected a warning for %s, got:\n%s", repo, out)
		}
	}
	if strings.Contains(out, "repo=acme-corp/frontend") {
		t.Errorf("unexpected warning for the matched override acme-corp/frontend:\n%s", out)
	}
}

func TestResolveSorted(t *testing.T) {
	reg := New(newMockLister())

	targets := config.TargetsConfig{
		Include: []string{"acme-corp/*"},
	}

	results, err := reg.Resolve(context.Background(), targets)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for i := 1; i < len(results); i++ {
		if results[i].Repo < results[i-1].Repo {
			t.Errorf("results not sorted: %s comes after %s", results[i].Repo, results[i-1].Repo)
		}
	}
}

func TestResolveInvalidPattern(t *testing.T) {
	reg := New(newMockLister())

	targets := config.TargetsConfig{
		Include: []string{"no-slash"},
	}

	_, err := reg.Resolve(context.Background(), targets)
	if err == nil {
		t.Fatal("expected error for invalid pattern")
	}
}

// "/foo" and "foo/" parse as len-2 splits, so the original length check let them
// through with an empty half. An empty owner reaches ListByTopic as an empty org
// qualifier, turning the scoped search back into a global one (GH #41).
func TestParsePatternRejectsEmptyHalves(t *testing.T) {
	tests := []struct {
		pattern string
		wantErr bool
	}{
		{"acme-corp/*", false},
		{"acme-corp/api-*", false},
		{"/foo", true},
		{"foo/", true},
		{"/", true},
		{"acme-corp", true},
		{"", true},
	}

	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			org, glob, err := parsePattern(tt.pattern)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got org=%q glob=%q", org, glob)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if org == "" || glob == "" {
				t.Errorf("parsed to an empty half: org=%q glob=%q", org, glob)
			}
		})
	}
}

func TestResolveRejectsMalformedInclude(t *testing.T) {
	reg := New(newMockLister())

	_, err := reg.Resolve(context.Background(), config.TargetsConfig{
		Include: []string{"/foo"},
		Topics:  []string{"claude-managed"},
	})
	if err == nil {
		t.Fatal("expected an error for an include pattern with an empty owner")
	}
	if !strings.Contains(err.Error(), "owner is empty") {
		t.Errorf("expected the error to name the empty owner, got: %v", err)
	}
}
