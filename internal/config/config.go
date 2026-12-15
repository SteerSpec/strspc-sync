package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	sslog "github.com/SteerSpec/strspc-sync/internal/log"
)

// SyncConfig is the schema of steerspec-sync.yml, the SyncManifest (SYNCCFG-001). Validate checks the required
// fields and their values; unknown keys are ignored when decoding, not rejected.
type SyncConfig struct {
	Version     string            `yaml:"version"`
	CentralRepo string            `yaml:"central-repo,omitempty"`
	Auth        AuthConfig        `yaml:"auth"`
	Variables   map[string]string `yaml:"variables,omitempty"`
	Templates   []TemplateConfig  `yaml:"templates"`
	Targets     TargetsConfig     `yaml:"targets"`
	Sync        SyncBehavior      `yaml:"sync,omitempty"`
	Monitor     MonitorBehavior   `yaml:"monitor,omitempty"`
	Conflicts   ConflictBehavior  `yaml:"conflicts,omitempty"`
}

type AuthConfig struct {
	Method         string `yaml:"method"`
	AppID          string `yaml:"app-id,omitempty"`
	PrivateKey     string `yaml:"private-key,omitempty"`
	InstallationID string `yaml:"installation-id,omitempty"`
	Token          string `yaml:"token,omitempty"`
}

// TemplateConfig is one Template: a source rendered into the managed file at Destination in each target
// repository (TMPLT-001). Its Version is set by the template author and never inferred (SYNCVRS-005).
type TemplateConfig struct {
	ID      string `yaml:"id"`
	Version string `yaml:"version"`
	Type    string `yaml:"type"`
	Source  string `yaml:"source"`
	// Sources picks a source by target visibility (public, internal, private).
	// A value is a path in the central repo or "owner/repo:path" in another
	// repo; Source is the fallback for visibilities not listed.
	Sources     map[string]string `yaml:"sources,omitempty"`
	Destination string            `yaml:"destination"`
	Strategy    string            `yaml:"strategy"`
	Variables   map[string]string `yaml:"variables,omitempty"`
}

// TargetsConfig is the ComponentRegistry: the target repositories are defined in the targets section of the
// SyncManifest (CMPREG-002).
type TargetsConfig struct {
	Include   []string         `yaml:"include"`
	Exclude   []string         `yaml:"exclude,omitempty"`
	Topics    []string         `yaml:"topics,omitempty"`
	Overrides []TargetOverride `yaml:"overrides,omitempty"`
}

// TargetOverride holds the settings of one repository in targets.overrides (SYNCCFG-043..049).
type TargetOverride struct {
	Repo             string            `yaml:"repo"`
	DefaultBranch    string            `yaml:"default-branch,omitempty"`
	Variables        map[string]string `yaml:"variables,omitempty"`
	ExcludeTemplates []string          `yaml:"exclude-templates,omitempty"`
	IncludeTemplates []string          `yaml:"include-templates,omitempty"`

	// DeprecatedKeys lists the snake_case aliases this override was written with (SYNCCFG-053), so Load can warn.
	DeprecatedKeys []string `yaml:"-"`
}

// overrideAliases maps each deprecated snake_case override key to the kebab-case key it stands for (SYNCCFG-053).
var overrideAliases = []struct{ alias, key string }{
	{"default_branch", "default-branch"},
	{"exclude_templates", "exclude-templates"},
	{"include_templates", "include-templates"},
}

// UnmarshalYAML reads an override in its kebab-case keys and accepts the snake_case keys of earlier releases as
// deprecated aliases (SYNCCFG-053). An override that sets a key under both spellings is rejected as ambiguous.
func (o *TargetOverride) UnmarshalYAML(node *yaml.Node) error {
	type plain TargetOverride
	var raw struct {
		plain                 `yaml:",inline"`
		AliasDefaultBranch    string   `yaml:"default_branch"`
		AliasExcludeTemplates []string `yaml:"exclude_templates"`
		AliasIncludeTemplates []string `yaml:"include_templates"`
	}
	if err := node.Decode(&raw); err != nil {
		return err
	}
	*o = TargetOverride(raw.plain)

	set := make(map[string]bool, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		set[node.Content[i].Value] = true
	}
	for _, a := range overrideAliases {
		if !set[a.alias] {
			continue
		}
		if set[a.key] {
			return fmt.Errorf("line %d: override sets both %s and its deprecated alias %s", node.Line, a.key, a.alias)
		}
		o.DeprecatedKeys = append(o.DeprecatedKeys, a.alias)
	}
	if set["default_branch"] {
		o.DefaultBranch = raw.AliasDefaultBranch
	}
	if set["exclude_templates"] {
		o.ExcludeTemplates = raw.AliasExcludeTemplates
	}
	if set["include_templates"] {
		o.IncludeTemplates = raw.AliasIncludeTemplates
	}
	return nil
}

type SyncBehavior struct {
	Concurrency   int    `yaml:"concurrency,omitempty"`
	PRLabel       string `yaml:"pr-label,omitempty"`
	CloseStalePRs *bool  `yaml:"close-stale-prs,omitempty"`
	DryRun        bool   `yaml:"dry-run,omitempty"`
	// CommitPrefix is what precedes ": update <template-id> to <version>" in
	// the commit messages sync writes to target repos and to the central repo's
	// deployment state. Defaults to DefaultCommitPrefix, a conventional-commit
	// type and scope, so commitlint and semantic-PR checks accept sync commits.
	CommitPrefix string `yaml:"commit-prefix,omitempty"`
	// PRTitlePrefix is the same for SyncPullRequest titles. Defaults to
	// DefaultPRTitlePrefix.
	PRTitlePrefix string `yaml:"pr-title-prefix,omitempty"`
	// PRGrouping is PRGroupingTemplate (one SyncPullRequest per template for a target) or PRGroupingRepo (one per
	// target, carrying every template that is out of date for it) (SYNCCFG-031). Defaults to PRGroupingTemplate.
	PRGrouping string `yaml:"pr-grouping,omitempty"`
}

// The values of sync.pr-grouping (SYNCCFG-031).
const (
	PRGroupingTemplate = "template"
	PRGroupingRepo     = "repo"
)

// DefaultCommitPrefix and DefaultPRTitlePrefix are the conventional-commit
// type(scope) used for sync commits and PR titles when the config does not set
// sync.commit-prefix or sync.pr-title-prefix.
const (
	DefaultCommitPrefix  = "chore(steerspec-sync)"
	DefaultPRTitlePrefix = "chore(steerspec-sync)"
)

// MonitorBehavior has no schedule: the trigger of the workflow that calls the
// action schedules monitor runs, and a `schedule` key is ignored.
type MonitorBehavior struct {
	IssueLabel string `yaml:"issue-label,omitempty"`
	AutoClose  *bool  `yaml:"auto-close,omitempty"`
}

// ConflictBehavior has no schedule: the trigger of the workflow that calls the
// action schedules conflict runs, and a `schedule` key is ignored.
type ConflictBehavior struct {
	Tiers      []int  `yaml:"tiers,omitempty"`
	IssueLabel string `yaml:"issue-label,omitempty"`
	// AutoClose closes a conflict issue once the conflict it reported is gone
	// (same semantics as monitor.auto-close). Defaults to true.
	AutoClose *bool `yaml:"auto-close,omitempty"`
	// SeverityThreshold is the lowest severity a conflict needs for an issue: critical, warning or info. Defaults to
	// warning (CNFLACT-006).
	SeverityThreshold string `yaml:"severity-threshold,omitempty"`
}

var (
	validAuthMethods   = map[string]bool{"github-app": true, "pat": true, "github-token": true}
	validTemplateTypes = map[string]bool{"claude-md": true, "skill": true, "agent": true, "config": true, "custom": true}
	validStrategies    = map[string]bool{"mustache": true, "marker": true, "full-replace": true}
	validConflictTiers = map[int]bool{1: true, 2: true, 3: true}
	validSeverities    = map[string]bool{"critical": true, "warning": true, "info": true}
	validVisibilities  = map[string]bool{"public": true, "internal": true, "private": true}
	// MAJOR.MINOR.PATCH with no leading zeros (SemVer 2.0.0 §2) and no pre-release or build suffix.
	semverRE     = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`)
	sourceRepoRE = regexp.MustCompile(`^([a-zA-Z0-9._-]+/[a-zA-Z0-9._-]+):(.+)$`)
)

// ParseSource splits a template source into its repository ("owner/repo") and
// path. A bare path has an empty repository and means the central repo.
func ParseSource(src string) (repo, path string, err error) {
	if src == "" {
		return "", "", fmt.Errorf("source must not be empty")
	}
	if m := sourceRepoRE.FindStringSubmatch(src); m != nil {
		if err := checkRepoPath(m[2]); err != nil {
			return "", "", fmt.Errorf("source %q: %w", src, err)
		}
		return m[1], m[2], nil
	}
	if strings.Contains(src, ":") {
		return "", "", fmt.Errorf("source %q must be a path or owner/repo:path", src)
	}
	if err := checkRepoPath(src); err != nil {
		return "", "", fmt.Errorf("source %q: %w", src, err)
	}
	return "", src, nil
}

// checkRepoPath reports why p is not a path relative to a repository's root, the form a template source
// (TMPLT-004) and destination (TMPLT-005) take: not empty, not absolute, "/" separators only, no empty, "." or
// ".." segment (so it cannot leave the repository or name it in two ways), and no control character.
func checkRepoPath(p string) error {
	switch {
	case p == "":
		return fmt.Errorf("path must not be empty")
	case strings.HasPrefix(p, "/"):
		return fmt.Errorf("path %q must be relative to the repository root, not absolute", p)
	case strings.Contains(p, `\`):
		return fmt.Errorf("path %q must use / as separator, not \\", p)
	case strings.ContainsFunc(p, unicode.IsControl):
		return fmt.Errorf("path %q must not contain control characters", p)
	}
	for _, seg := range strings.Split(p, "/") {
		switch seg {
		case "":
			return fmt.Errorf("path %q must not have an empty segment (a doubled or trailing /)", p)
		case ".", "..":
			return fmt.Errorf("path %q must not have a %q segment", p, seg)
		}
	}
	return nil
}

// checkTemplateID reports why id cannot name a template. Sync branches embed the id (SYNCPR-002, SYNCPR-008), so it
// must be valid inside a git ref name. "/" is allowed between non-empty segments; a segment may not start or end with
// "." or end with ".lock", and the id may not hold "..", "@{", a space, a control character or any of ~^:?*[\.
func checkTemplateID(id string) error {
	switch {
	case strings.ContainsFunc(id, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }):
		return fmt.Errorf("must not contain whitespace or control characters")
	case strings.ContainsAny(id, `~^:?*[\`):
		return fmt.Errorf(`must not contain any of ~^:?*[\`)
	case strings.Contains(id, ".."), strings.Contains(id, "@{"):
		return fmt.Errorf(`must not contain ".." or "@{"`)
	}
	for _, seg := range strings.Split(id, "/") {
		switch {
		case seg == "":
			return fmt.Errorf("must not have an empty segment (a leading, doubled or trailing /)")
		case strings.HasPrefix(seg, "."), strings.HasSuffix(seg, "."), strings.HasSuffix(seg, ".lock"):
			return fmt.Errorf(`must not have a segment starting or ending with "." or ending with ".lock"`)
		}
	}
	return nil
}

// checkSharedDestinations rejects, with pr-grouping "repo", a destination shared by templates that cannot be
// rendered one onto the other in a single file. Only the marker strategy keeps the content it is rendered onto;
// mustache and full-replace overwrite it, so the bundle could not hold both templates.
func checkSharedDestinations(cfg *SyncConfig) error {
	if cfg.Sync.PRGrouping != PRGroupingRepo {
		return nil
	}
	byDest := make(map[string][]int)
	for i, tmpl := range cfg.Templates {
		byDest[tmpl.Destination] = append(byDest[tmpl.Destination], i)
	}
	for i, tmpl := range cfg.Templates {
		shared := byDest[tmpl.Destination]
		if len(shared) > 1 && tmpl.Strategy != "marker" {
			return fmt.Errorf("templates[%d] (%s) shares destination %s with %d other template(s): with "+
				"sync.pr-grouping %q, templates sharing a destination must all use the marker strategy",
				i, tmpl.ID, tmpl.Destination, len(shared)-1, PRGroupingRepo)
		}
	}
	return nil
}

func Load(path string) (*SyncConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config: %w", err)
	}

	var cfg SyncConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}

	ApplyDefaults(&cfg)

	if err := Validate(&cfg); err != nil {
		return nil, fmt.Errorf("validating config: %w", err)
	}
	warnDeprecatedKeys(&cfg)

	return &cfg, nil
}

func ApplyDefaults(cfg *SyncConfig) {
	if cfg.Sync.Concurrency == 0 {
		cfg.Sync.Concurrency = 5
	}
	if cfg.Sync.PRLabel == "" {
		cfg.Sync.PRLabel = "steerspec-sync"
	}
	if cfg.Sync.CloseStalePRs == nil {
		t := true
		cfg.Sync.CloseStalePRs = &t
	}
	if cfg.Sync.CommitPrefix == "" {
		cfg.Sync.CommitPrefix = DefaultCommitPrefix
	}
	if cfg.Sync.PRTitlePrefix == "" {
		cfg.Sync.PRTitlePrefix = DefaultPRTitlePrefix
	}
	if cfg.Sync.PRGrouping == "" {
		cfg.Sync.PRGrouping = PRGroupingTemplate
	}

	if cfg.Monitor.IssueLabel == "" {
		cfg.Monitor.IssueLabel = "steerspec-drift"
	}
	if cfg.Monitor.AutoClose == nil {
		t := true
		cfg.Monitor.AutoClose = &t
	}

	if len(cfg.Conflicts.Tiers) == 0 {
		cfg.Conflicts.Tiers = []int{1, 2}
	}
	if cfg.Conflicts.IssueLabel == "" {
		cfg.Conflicts.IssueLabel = "steerspec-conflict"
	}
	if cfg.Conflicts.AutoClose == nil {
		t := true
		cfg.Conflicts.AutoClose = &t
	}
	if cfg.Conflicts.SeverityThreshold == "" {
		cfg.Conflicts.SeverityThreshold = "warning"
	}
}

func Validate(cfg *SyncConfig) error {
	if cfg.Version == "" {
		return fmt.Errorf("version is required")
	}
	// SYNCCFG-003: the config schema version is a semver, checked like template versions (GH #175).
	if !semverRE.MatchString(cfg.Version) {
		return fmt.Errorf("version %q must be a semver (e.g. \"1.0.0\")", cfg.Version)
	}

	if !validAuthMethods[cfg.Auth.Method] {
		return fmt.Errorf("auth.method must be one of: github-app, pat, github-token")
	}

	switch cfg.Auth.Method {
	case "github-app":
		// app-id and private-key may arrive via env vars; validated post-resolution in newGHClient()
		// and rejected when missing by github.NewClient (SYNCCFG-013).
	case "pat":
		// SYNCCFG-014: a pat section must hold the token itself.
		if cfg.Auth.Token == "" {
			return fmt.Errorf("auth.token is required for pat method")
		}
	case "github-token":
		// SYNCCFG-014: without a token field, newGHClient reads GITHUB_TOKEN.
		// Token can be empty in config; resolved from GITHUB_TOKEN env var at runtime
	}

	for name, v := range map[string]string{"sync.commit-prefix": cfg.Sync.CommitPrefix, "sync.pr-title-prefix": cfg.Sync.PRTitlePrefix} {
		if strings.ContainsAny(v, "\r\n") || strings.TrimSpace(v) != v {
			return fmt.Errorf("%s %q must be a single line without surrounding whitespace", name, v)
		}
	}

	switch cfg.Sync.PRGrouping {
	case "", PRGroupingTemplate, PRGroupingRepo: // "" is the default, "template"
	default:
		return fmt.Errorf("sync.pr-grouping %q must be one of: %s, %s", cfg.Sync.PRGrouping, PRGroupingTemplate,
			PRGroupingRepo)
	}

	if cfg.CentralRepo != "" {
		if matched, _ := regexp.MatchString(`^[a-zA-Z0-9._-]+/[a-zA-Z0-9._-]+$`, cfg.CentralRepo); !matched {
			return fmt.Errorf("central-repo must be in owner/repo format, got %q", cfg.CentralRepo)
		}
	}

	if len(cfg.Templates) == 0 {
		return fmt.Errorf("at least one template is required")
	}

	// SYNCCFG-036: every template defines id, version, type, destination and strategy; a missing type or strategy
	// fails the validTemplateTypes / validStrategies checks below.
	seen := make(map[string]bool)
	for i, tmpl := range cfg.Templates {
		if tmpl.ID == "" {
			return fmt.Errorf("templates[%d].id is required", i)
		}
		if err := checkTemplateID(tmpl.ID); err != nil {
			return fmt.Errorf("templates[%d].id %q: %w", i, tmpl.ID, err)
		}
		if seen[tmpl.ID] {
			return fmt.Errorf("duplicate template id: %s", tmpl.ID)
		}
		seen[tmpl.ID] = true

		if tmpl.Version == "" {
			return fmt.Errorf("templates[%d].version is required", i)
		}
		if !semverRE.MatchString(tmpl.Version) {
			return fmt.Errorf("templates[%d].version %q must be a semver (e.g. \"1.0.0\")", i, tmpl.Version)
		}

		if tmpl.Source == "" && len(tmpl.Sources) == 0 {
			return fmt.Errorf("templates[%d] needs source or sources", i)
		}
		if tmpl.Source != "" {
			if _, _, err := ParseSource(tmpl.Source); err != nil {
				return fmt.Errorf("templates[%d].source: %w", i, err)
			}
		}
		for vis, src := range tmpl.Sources {
			if !validVisibilities[vis] {
				return fmt.Errorf("templates[%d].sources key %q must be one of: public, internal, private", i, vis)
			}
			if _, _, err := ParseSource(src); err != nil {
				return fmt.Errorf("templates[%d].sources.%s: %w", i, vis, err)
			}
		}

		if tmpl.Destination == "" {
			return fmt.Errorf("templates[%d].destination is required", i)
		}
		if err := checkRepoPath(tmpl.Destination); err != nil {
			return fmt.Errorf("templates[%d].destination: %w", i, err)
		}

		if !validTemplateTypes[tmpl.Type] {
			return fmt.Errorf("templates[%d].type %q is not valid", i, tmpl.Type)
		}
		if !validStrategies[tmpl.Strategy] {
			return fmt.Errorf("templates[%d].strategy %q is not valid", i, tmpl.Strategy)
		}
	}
	if err := checkSharedDestinations(cfg); err != nil {
		return err
	}

	if len(cfg.Targets.Include) == 0 {
		return fmt.Errorf("targets.include must not be empty")
	}
	if err := checkOverrides(cfg.Targets.Overrides, seen); err != nil {
		return err
	}

	for _, tier := range cfg.Conflicts.Tiers {
		if !validConflictTiers[tier] {
			return fmt.Errorf("conflict tier %d is not valid (must be 1, 2, or 3)", tier)
		}
	}
	if t := cfg.Conflicts.SeverityThreshold; t != "" && !validSeverities[t] {
		return fmt.Errorf("conflicts.severity-threshold %q is not valid (must be critical, warning or info)", t)
	}

	return nil
}

// checkOverrides rejects an override that sets both include-templates and exclude-templates (SYNCCFG-049), or that
// names in either list a template ID the templates section does not define (SYNCCFG-054). templateIDs holds the IDs
// the templates section defines.
func checkOverrides(overrides []TargetOverride, templateIDs map[string]bool) error {
	for i, o := range overrides {
		if o.IncludeTemplates != nil && o.ExcludeTemplates != nil {
			return fmt.Errorf("targets.overrides[%d] (%s) sets both include-templates and exclude-templates: "+
				"set one of them", i, o.Repo)
		}
		for _, list := range []struct {
			key string
			ids []string
		}{{"include-templates", o.IncludeTemplates}, {"exclude-templates", o.ExcludeTemplates}} {
			for _, id := range list.ids {
				if !templateIDs[id] {
					return fmt.Errorf("targets.overrides[%d] (%s) %s names template %q, which is not "+
						"defined in templates", i, o.Repo, list.key, id)
				}
			}
		}
	}
	return nil
}

// warnDeprecatedKeys logs one warning per deprecated snake_case key an override uses (SYNCCFG-053).
func warnDeprecatedKeys(cfg *SyncConfig) {
	for _, o := range cfg.Targets.Overrides {
		for _, alias := range o.DeprecatedKeys {
			sslog.L().Warn("deprecated config key: use its kebab-case form",
				"operation", "config", "repo", o.Repo, "key", "targets.overrides."+alias,
				"use", strings.ReplaceAll(alias, "_", "-"))
		}
	}
}
