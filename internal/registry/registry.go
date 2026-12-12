package registry

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/SteerSpec/strspc-sync/internal/config"
	sslog "github.com/SteerSpec/strspc-sync/internal/log"
)

// ResolvedRepo represents a repository resolved from the GitHub API.
type ResolvedRepo struct {
	Owner         string
	Name          string
	FullName      string // "owner/repo"
	DefaultBranch string
	Topics        []string
	Visibility    string // "public", "internal" or "private"
}

// RepoLister is the interface needed from the GitHub client.
type RepoLister interface {
	ListByOrg(ctx context.Context, org string) ([]*ResolvedRepo, error)
	ListByTopic(ctx context.Context, topic, org string) ([]*ResolvedRepo, error)
}

// ResolvedTarget represents a fully resolved target repository.
type ResolvedTarget struct {
	Repo          string
	DefaultBranch string
	Visibility    string
	// Variables holds the variables of the repository's override only (SYNCCFG-045, SYNCCFG-046); the caller merges
	// them over the global and template variables.
	Variables        map[string]string
	ExcludeTemplates []string
	IncludeTemplates []string
}

// ErrNoTargets is returned by Resolve when the include and topic patterns, minus the exclusions, match no
// repository: a registry has one or more targets (CMPREG-003), so a run that would sync or scan nothing fails
// instead of completing. The usual cause is a token that cannot list the organization's repositories.
var ErrNoTargets = errors.New("no target repositories resolved")

// Registry resolves target configurations into concrete repository targets.
type Registry struct {
	lister RepoLister
}

// New creates a new Registry.
func New(lister RepoLister) *Registry {
	return &Registry{lister: lister}
}

// Resolve resolves the targets configuration into a list of ResolvedTargets.
func (r *Registry) Resolve(ctx context.Context, targets config.TargetsConfig) ([]ResolvedTarget, error) {
	repoMap := make(map[string]*ResolvedRepo)

	// Orgs named by include patterns. Topic resolution is confined to these:
	// include is org-scoped by construction, and topics must be too.
	inScopeOrgs := make(map[string]bool)

	// Process include patterns
	for _, pattern := range targets.Include {
		org, globPat, err := parsePattern(pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid include pattern %q: %w", pattern, err)
		}
		inScopeOrgs[org] = true

		repos, err := r.lister.ListByOrg(ctx, org)
		if err != nil {
			return nil, fmt.Errorf("listing repos for org %q: %w", org, err)
		}
		sslog.L().Info("listed organization repositories",
			"operation", "resolve", "org", org, "pattern", pattern, "discovered", len(repos))

		for _, repo := range repos {
			matched, err := path.Match(globPat, repo.Name)
			if err != nil {
				return nil, fmt.Errorf("matching pattern %q against %q: %w", globPat, repo.Name, err)
			}
			if matched {
				repoMap[repo.FullName] = repo
			}
		}
	}

	// Process topic-based includes, once per in-scope org.
	//
	// A bare "topic:x" search returns every repository the token can see, in any
	// organization. Under a broadly-scoped PAT that meant sync could create
	// branches and open PRs in repos the config never named, and targets.exclude
	// could not prevent it because exclude only considers explicitly listed orgs
	// (GH #41). The query below is org-qualified, and the owner is re-checked on
	// the way in so a future caller of ListByTopic cannot reopen the gap.
	orgs := make([]string, 0, len(inScopeOrgs))
	for org := range inScopeOrgs {
		orgs = append(orgs, org)
	}
	sort.Strings(orgs)

	for _, topic := range targets.Topics {
		for _, org := range orgs {
			repos, err := r.lister.ListByTopic(ctx, topic, org)
			if err != nil {
				return nil, fmt.Errorf("listing repos for topic %q in org %q: %w", topic, org, err)
			}
			for _, repo := range repos {
				if !inScopeOrgs[repo.Owner] {
					continue
				}
				repoMap[repo.FullName] = repo
			}
		}
	}

	// Apply exclusions
	for _, pattern := range targets.Exclude {
		org, globPat, err := parsePattern(pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid exclude pattern %q: %w", pattern, err)
		}

		for fullName, repo := range repoMap {
			if repo.Owner != org {
				continue
			}
			matched, err := path.Match(globPat, repo.Name)
			if err != nil {
				return nil, fmt.Errorf("matching exclude pattern %q against %q: %w", globPat, repo.Name, err)
			}
			if matched {
				delete(repoMap, fullName)
			}
		}
	}

	// Build override index
	overrideIndex := make(map[string]config.TargetOverride, len(targets.Overrides))
	for _, o := range targets.Overrides {
		overrideIndex[o.Repo] = o
	}

	// Build resolved targets
	var results []ResolvedTarget
	for _, repo := range repoMap {
		rt := ResolvedTarget{
			Repo:          repo.FullName,
			DefaultBranch: repo.DefaultBranch,
			Visibility:    repo.Visibility,
		}

		if override, ok := overrideIndex[repo.FullName]; ok {
			if override.DefaultBranch != "" {
				rt.DefaultBranch = override.DefaultBranch
			}
			rt.Variables = override.Variables
			rt.ExcludeTemplates = override.ExcludeTemplates
			rt.IncludeTemplates = override.IncludeTemplates
		}

		results = append(results, rt)
	}

	// SYNCCFG-055: an override whose repo the targets section does not resolve to (misspelt, excluded, or outside
	// include and topics) would otherwise be ignored without a word. A run's --target-filter is applied after this,
	// so an override for a repository the filter leaves out is not reported.
	for _, o := range targets.Overrides {
		if _, ok := repoMap[o.Repo]; !ok {
			sslog.L().Warn("override matches no target repository",
				"operation", "resolve", "repo", o.Repo)
		}
	}

	if len(results) == 0 {
		return nil, fmt.Errorf("%w: check that the token can list the organization's repositories (a fine-grained "+
			"PAT only sees the organization it was issued for) and that targets.include %v, targets.topics %v and "+
			"targets.exclude %v leave at least one repository", ErrNoTargets, targets.Include, targets.Topics,
			targets.Exclude)
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Repo < results[j].Repo
	})

	return results, nil
}

// parsePattern splits "owner/glob" into owner and glob parts.
//
// Both halves must be non-empty. "/foo" would otherwise yield an empty owner,
// which reaches ListByTopic as an empty org qualifier and turns a scoped search
// back into a global one (GH #41).
func parsePattern(pattern string) (org, glob string, err error) {
	parts := strings.SplitN(pattern, "/", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("pattern must be in 'owner/glob' format")
	}
	if parts[0] == "" {
		return "", "", fmt.Errorf("pattern must be in 'owner/glob' format: owner is empty")
	}
	if parts[1] == "" {
		return "", "", fmt.Errorf("pattern must be in 'owner/glob' format: glob is empty")
	}
	return parts[0], parts[1], nil
}
