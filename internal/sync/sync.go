package sync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	gosync "sync"
	"time"

	"github.com/google/uuid"

	"github.com/SteerSpec/strspc-sync/internal/config"
	gh "github.com/SteerSpec/strspc-sync/internal/github"
	"github.com/SteerSpec/strspc-sync/internal/hash"
	sslog "github.com/SteerSpec/strspc-sync/internal/log"
	"github.com/SteerSpec/strspc-sync/internal/registry"
	"github.com/SteerSpec/strspc-sync/internal/state"
	"github.com/SteerSpec/strspc-sync/internal/template"
)

// Status is the outcome of a sync run (SYNCOP-010). A run is synchronous and is never reported while it is still
// in progress, so it has only these two values.
type Status string

const (
	// StatusCompleted is a run that finished, possibly with errors on some targets.
	StatusCompleted Status = "completed"
	// StatusFailed is a run that could not start, or that had errors and created or updated no PR.
	StatusFailed Status = "failed"
)

// Trigger is what started a sync run (SYNCOP-003).
type Trigger string

const (
	// TriggerPush is a run started by a push to the central repository.
	TriggerPush Trigger = "push"
	// TriggerManual is a run started by hand: workflow_dispatch, a local invocation, or any other event.
	TriggerManual Trigger = "manual"
	// TriggerSchedule is a run started by a cron schedule.
	TriggerSchedule Trigger = "schedule"
)

// Valid reports whether t is one of the three triggers a run may have.
func (t Trigger) Valid() bool {
	switch t {
	case TriggerPush, TriggerManual, TriggerSchedule:
		return true
	}
	return false
}

// Result represents the outcome of a sync operation.
type Result struct {
	ID        string    `json:"id"`
	Trigger   Trigger   `json:"trigger"`
	Timestamp time.Time `json:"timestamp"`
	Status    Status    `json:"status"`
	// ReposTargeted is how many repositories the targets section resolved
	// to after include, exclude, topics and the --target-filter. Zero means
	// the token could not list the organization or nothing matched, which
	// otherwise looks exactly like a run with nothing to do (GH #59).
	ReposTargeted int          `json:"repos_targeted"`
	PRsCreated    int          `json:"prs_created"`
	PRsUpdated    int          `json:"prs_updated"`
	ReposSkipped  int          `json:"repos_skipped"`
	Errors        int          `json:"errors"`
	RepoResults   []RepoResult `json:"repo_results"`
}

// RepoResult represents the outcome of syncing a single template to a single repo.
type RepoResult struct {
	Repo       string `json:"repo"`
	Status     string `json:"status"`
	PRNumber   int    `json:"pr_number,omitempty"`
	PRURL      string `json:"pr_url,omitempty"`
	Error      string `json:"error,omitempty"`
	TemplateID string `json:"template_id"`
}

// Options configures a sync run.
type Options struct {
	ConfigPath     string
	DryRun         bool
	TargetFilter   string
	TemplateFilter string
	Force          bool
	// Trigger is what started the run. Empty means TriggerManual; any other value outside the three triggers is
	// rejected before the run starts.
	Trigger Trigger
}

// Syncer orchestrates template synchronization across repositories.
type Syncer struct {
	cfg          *config.SyncConfig
	ghClient     *gh.Client
	reg          *registry.Registry
	centralOwner string
	centralRepo  string
	stateMu      gosync.Mutex
	state        *state.DeploymentState
	stateSHA     string // SHA of the state file for updates
	// stateLoaded fingerprints the state as read from the central repo. It is
	// empty when no state was read, so a first run always writes (GH #100).
	stateLoaded string
}

// New creates a new Syncer. The centralOwner and centralRepo identify the
// repository that holds templates and deployment state.
func New(cfg *config.SyncConfig, ghClient *gh.Client, centralOwner, centralRepo string) *Syncer {
	return &Syncer{
		cfg:          cfg,
		ghClient:     ghClient,
		reg:          registry.New(&registry.GitHubLister{Repos: ghClient.Repos}),
		centralOwner: centralOwner,
		centralRepo:  centralRepo,
	}
}

// Run executes the sync operation.
func (s *Syncer) Run(ctx context.Context, opts Options) (*Result, error) {
	trigger := opts.Trigger
	if trigger == "" {
		trigger = TriggerManual
	}
	if !trigger.Valid() {
		// No run starts, so there is no Result to report a trigger outside the three.
		return nil, fmt.Errorf("invalid trigger %q: must be one of %q, %q, %q",
			trigger, TriggerPush, TriggerManual, TriggerSchedule)
	}
	result := &Result{
		ID:        uuid.New().String(),
		Trigger:   trigger,
		Timestamp: time.Now().UTC(),
	}

	// Parse the filters before any API call, so a malformed glob fails fast.
	targetFilter, err := registry.ParseFilter(opts.TargetFilter)
	if err != nil {
		result.Status = StatusFailed
		return result, fmt.Errorf("--target-filter: %w", err)
	}
	templateFilter, err := registry.ParseFilter(opts.TemplateFilter)
	if err != nil {
		result.Status = StatusFailed
		return result, fmt.Errorf("--template-filter: %w", err)
	}

	// Resolve targets
	targets, err := s.reg.Resolve(ctx, s.cfg.Targets)
	if err != nil {
		result.Status = StatusFailed
		return result, fmt.Errorf("resolving targets: %w", err)
	}

	targets = filterTargets(targets, targetFilter)
	result.ReposTargeted = len(targets)
	if len(targets) == 0 {
		sslog.L().Warn("--target-filter matched none of the resolved target repositories (Resolve fails on an empty registry)",
			"operation", "sync", "target_filter", opts.TargetFilter)
	} else {
		names := make([]string, 0, len(targets))
		for _, t := range targets {
			names = append(names, t.Repo)
		}
		sslog.L().Info("resolved target repositories",
			"operation", "sync", "count", len(targets), "repos", names)
	}

	// Load deployment state from central repo
	s.state, s.stateSHA, err = s.loadState(ctx)
	if err != nil {
		sslog.L().Warn("could not load deployment state, starting fresh",
			"operation", "sync", "err", err)
		s.state = state.NewDeploymentState()
		s.stateLoaded = ""
	} else if fp, ferr := s.state.Fingerprint(); ferr == nil {
		s.stateLoaded = fp
	}

	templates := filterTemplates(s.cfg.Templates, templateFilter)

	dryRun := opts.DryRun || s.cfg.Sync.DryRun

	// Build work items: one per target and template, or with pr-grouping "repo" one per target carrying all of its
	// templates (SYNCCFG-031).
	type workItem struct {
		target    registry.ResolvedTarget
		templates []config.TemplateConfig
	}
	bundled := s.cfg.Sync.PRGrouping == config.PRGroupingRepo
	var items []workItem
	for _, target := range targets {
		var applied []config.TemplateConfig
		for _, tmpl := range templates {
			if shouldApplyTemplate(target, tmpl.ID) {
				applied = append(applied, tmpl)
			}
		}
		switch {
		case len(applied) == 0:
		case bundled:
			items = append(items, workItem{target: target, templates: applied})
		default:
			for _, tmpl := range applied {
				items = append(items, workItem{target: target, templates: []config.TemplateConfig{tmpl}})
			}
		}
	}

	// Process with concurrency limit
	concurrency := s.cfg.Sync.Concurrency
	if concurrency <= 0 {
		concurrency = 5
	}
	sem := make(chan struct{}, concurrency)

	var mu gosync.Mutex
	var results []RepoResult

	var wg gosync.WaitGroup
	for _, item := range items {
		wg.Add(1)
		go func(it workItem) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			var rrs []RepoResult
			if bundled {
				rrs = s.syncBundle(ctx, it.target, it.templates, dryRun, opts.Force)
			} else {
				rrs = []RepoResult{s.syncOne(ctx, it.target, it.templates[0], dryRun, opts.Force)}
			}

			mu.Lock()
			results = append(results, rrs...)
			mu.Unlock()
		}(item)
	}
	wg.Wait()

	// Tally results. The templates of a repo-mode PR each have a result naming it; the PR is counted once.
	counted := make(map[string]bool)
	firstForPR := func(rr RepoResult) bool {
		key := fmt.Sprintf("%s#%d", rr.Repo, rr.PRNumber)
		if rr.PRNumber == 0 || !counted[key] {
			counted[key] = true
			return true
		}
		return false
	}
	for _, rr := range results {
		switch rr.Status {
		case "created":
			if firstForPR(rr) {
				result.PRsCreated++
			}
		case "updated":
			if firstForPR(rr) {
				result.PRsUpdated++
			}
		case "skipped":
			result.ReposSkipped++
		case "error":
			result.Errors++
		}
	}
	result.RepoResults = results

	// Save state back (skip on dry run).
	//
	// A sync that cannot record its results has violated SYNCOP-009 ("MUST
	// record results in the DeploymentState"), and every later run depends on
	// that state: without it the hash check never skips, and monitor and
	// conflict have nothing to compare against. This used to be logged at WARN
	// and dropped, so runs reported errors:0 while writing nothing (GH #43).
	if !dryRun {
		if err := s.saveState(ctx); err != nil {
			sslog.L().Error("could not save deployment state",
				"operation", "sync", "err", err)
			result.Errors++
		}
	}

	// Decided after the state write, so a run whose only error is failing to record its results is not completed.
	result.Status = StatusCompleted
	if result.Errors > 0 && result.PRsCreated == 0 && result.PRsUpdated == 0 {
		result.Status = StatusFailed
	}

	return result, nil
}

// templateSource locates a template's source file.
type templateSource struct {
	owner, repo, path string
}

// resolveSource picks the source for a target's visibility, falling back to
// tmpl.Source. A bare path lives in the central repo; "owner/repo:path" names
// another repository, so non-public text need not sit in a public central repo.
func (s *Syncer) resolveSource(tmpl config.TemplateConfig, visibility string) (templateSource, error) {
	raw := tmpl.Sources[visibility]
	if raw == "" {
		raw = tmpl.Source
	}
	if raw == "" {
		return templateSource{}, fmt.Errorf("template %q has no source for %s targets", tmpl.ID, visibility)
	}
	fullName, srcPath, err := config.ParseSource(raw)
	if err != nil {
		return templateSource{}, err
	}
	if fullName == "" {
		return templateSource{owner: s.centralOwner, repo: s.centralRepo, path: srcPath}, nil
	}
	owner, repo := splitRepo(fullName)
	return templateSource{owner: owner, repo: repo, path: srcPath}, nil
}

// rendering is one template rendered for one target, with what the deployment state recorded for it.
type rendering struct {
	src             templateSource
	existing        []byte // the destination's content the template was rendered onto
	destExists      bool
	rendered        []byte
	contentHash     string
	managed         managedSections
	prev            *state.TemplateState
	previousVersion string
}

// inSync reports whether the destination already holds the rendered content: there is nothing to propose. A missing
// file never counts as current, even when the template renders to nothing.
func (r rendering) inSync() bool {
	return r.destExists && bytes.Equal(r.rendered, r.existing)
}

func (s *Syncer) syncOne(ctx context.Context, target registry.ResolvedTarget, tmpl config.TemplateConfig, dryRun, force bool) RepoResult {
	r, failed := s.render(ctx, target, tmpl, nil)
	if failed != nil {
		return *failed
	}
	return s.syncRendered(ctx, target, tmpl, r, dryRun, force)
}

// render reads tmpl's source and the target's destination and renders it. rendered maps destinations to content an
// earlier template of the same repo-mode bundle already rendered: it replaces the default branch's content of that
// destination, so templates sharing a destination are rendered one onto the other. A non-nil RepoResult means the
// template cannot be delivered (an error, or a symlinked destination it skips).
func (s *Syncer) render(ctx context.Context, target registry.ResolvedTarget, tmpl config.TemplateConfig,
	rendered map[string][]byte,
) (rendering, *RepoResult) {
	rr := RepoResult{Repo: target.Repo, TemplateID: tmpl.ID}
	fail := func(format string, args ...any) (rendering, *RepoResult) {
		rr.Status = "error"
		rr.Error = fmt.Sprintf(format, args...)
		return rendering{}, &rr
	}
	owner, repo := splitRepo(target.Repo)

	// Read the template source for this target's visibility; a bare path is
	// relative to the central repo.
	src, err := s.resolveSource(tmpl, target.Visibility)
	if err != nil {
		return fail("resolving template source: %v", err)
	}
	templateContent, _, err := s.ghClient.Repos.GetFileContent(ctx, src.owner, src.repo, src.path, "")
	if err != nil {
		return fail("reading template source: %v", err)
	}

	// Merge variables: global < template < override (SYNCCFG-045, SYNCCFG-046), then the built-ins.
	vars := make(map[string]string)
	for k, v := range s.cfg.Variables {
		vars[k] = v
	}
	for k, v := range tmpl.Variables {
		vars[k] = v
	}
	for k, v := range target.Variables {
		vars[k] = v
	}
	// Add built-in variables
	vars["repo_name"] = repo
	vars["repo_owner"] = owner
	vars["repo_full_name"] = target.Repo

	// A symlink must be detected before the read: the Contents API follows a working link and returns the target
	// as a regular file, so the content alone never shows it (GH #82).
	isLink, err := s.ghClient.Repos.IsSymlink(ctx, owner, repo, tmpl.Destination, target.DefaultBranch)
	if err != nil {
		return fail("checking destination type: %v", err)
	}
	if isLink {
		// Writing through the Contents API would store the rendered template as the
		// symlink's target path, which git cannot check out.
		sslog.L().Warn("destination is a symlink, skipping",
			"operation", "sync", "template_id", tmpl.ID, "repo", target.Repo, "destination", tmpl.Destination)
		rr.Status = "skipped"
		rr.Error = fmt.Sprintf("destination %s is a symlink; point the template at the real file", tmpl.Destination)
		return rendering{}, &rr
	}

	// Read existing file from target repo. Only a 404 means it does not exist yet: after any other failure the
	// marker strategy would see an empty file and render the bare template over the whole destination.
	existingContent, destExists := rendered[tmpl.Destination]
	if !destExists {
		existingContent, _, err = s.ghClient.Repos.GetFileContent(ctx, owner, repo, tmpl.Destination, target.DefaultBranch)
		destExists = err == nil
		if err != nil && !isNotFound(err) {
			return fail("reading existing %s: %v", tmpl.Destination, err)
		}
	}

	// Render template
	out, err := template.Render(template.Strategy(tmpl.Strategy), templateContent, existingContent, vars)
	if err != nil {
		return fail("rendering template: %v", err)
	}

	// Compute hash
	managed, err := markerSections(tmpl, templateContent, out)
	if err != nil {
		return fail("reading managed sections: %v", err)
	}

	// What the deployment state last recorded for this repo/template. Read
	// before the force gate: the PR body reports the previous version
	// (SYNCPR-003) whether or not --force skipped the hash comparison.
	s.stateMu.Lock()
	prev := s.state.GetTemplateState(target.Repo, tmpl.ID)
	s.stateMu.Unlock()

	return rendering{
		src: src, existing: existingContent, destExists: destExists, rendered: out, contentHash: hash.HashBytes(out),
		managed: managed, prev: prev, previousVersion: baselineVersion(prev, tmpl.Version),
	}, nil
}

// markInSync handles a template whose destination already holds its render (r.inSync): nothing to propose, whatever
// the state or --force say. Without this, a forced run opened empty PRs for content that was already merged (GH #94),
// and a closed PR was reported as "target not updated" although the file is current.
func (s *Syncer) markInSync(ctx context.Context, target registry.ResolvedTarget, tmpl config.TemplateConfig,
	r rendering, dryRun bool, rr *RepoResult,
) {
	rr.Status = "skipped"
	if dryRun {
		return
	}
	owner, repo := splitRepo(target.Repo)
	// Bring the recorded PR status up to date first (GH #56), then the version and hash. A recorded PR still open
	// gets its label back if it lacks it.
	status, pr := s.refreshPRStatus(ctx, owner, repo, target.Repo, tmpl.ID, r.prev)
	s.repairPRLabel(ctx, owner, repo, status, pr, rr)
	s.recordInSync(target.Repo, tmpl, r.contentHash, r.managed)
}

// syncRendered proposes a rendered template in its own SyncPullRequest (pr-grouping "template").
func (s *Syncer) syncRendered(ctx context.Context, target registry.ResolvedTarget, tmpl config.TemplateConfig,
	r rendering, dryRun, force bool,
) RepoResult {
	rr := RepoResult{Repo: target.Repo, TemplateID: tmpl.ID}
	owner, repo := splitRepo(target.Repo)
	src, rendered, contentHash, managed, prev, previousVersion :=
		r.src, r.rendered, r.contentHash, r.managed, r.prev, r.previousVersion

	if r.inSync() {
		s.markInSync(ctx, target, tmpl, r, dryRun, &rr)
		return rr
	}

	// Check state - skip if hash matches and not forced. A record whose PR sync closed as stale is proposed again.
	if !force && prev != nil && prev.Hash == contentHash && prev.PRStatus != prSuperseded {
		rr.Status = "skipped"
		var status string
		if dryRun {
			// A dry run writes nothing (SYNCOP-009): the PR is looked up, the record is left as it is.
			status, _ = s.lookupPRStatus(ctx, owner, repo, prev)
		} else {
			var pr *gh.PullRequest
			status, pr = s.refreshPRStatus(ctx, owner, repo, target.Repo, tmpl.ID, prev)
			s.repairPRLabel(ctx, owner, repo, status, pr, &rr)
		}
		if status == "closed" {
			// The recorded PR was closed without merging, so the repo does not have this content. Retrying on
			// every run would reopen a PR someone declined on purpose; say so and leave the retry to --force
			// (GH #91).
			rr.PRNumber = prev.PRNumber
			rr.Error = fmt.Sprintf("sync PR #%d was closed without merging; run with force to open it again", prev.PRNumber)
			sslog.L().Warn("sync PR closed without merging, target not updated",
				"operation", "sync", "template_id", tmpl.ID, "repo", target.Repo, "pr_number", prev.PRNumber)
		}
		return rr
	}

	if dryRun {
		sslog.L().Info("dry-run: would sync template",
			"operation", "sync", "dry_run", true,
			"template_id", tmpl.ID, "repo", target.Repo, "destination", tmpl.Destination)
		rr.Status = "skipped"
		return rr
	}

	// Create or update branch
	branchName := fmt.Sprintf("steerspec-sync/%s/%s", tmpl.ID, tmpl.Version)

	// Get base branch SHA
	baseSHA, err := s.getBaseSHA(ctx, owner, repo, target.DefaultBranch)
	if err != nil {
		rr.Status = "error"
		rr.Error = fmt.Sprintf("getting base SHA: %v", err)
		return rr
	}

	// Create the branch. A 422 means it already exists, which is the normal case
	// on re-runs; anything else is a real failure and must not be swallowed —
	// every step below would otherwise operate on a branch that does not exist.
	createErr := s.ghClient.PullRequests.CreateBranch(ctx, owner, repo, branchName, baseSHA)
	if createErr != nil && !isAlreadyExists(createErr) {
		rr.Status = "error"
		rr.Error = fmt.Sprintf("creating branch: %v", createErr)
		return rr
	}
	// A branch this run created holds no commit of its own until the file is written. If the write fails, delete
	// it, so failed runs do not leave empty sync branches behind (GH #150). A branch that already existed may
	// carry an open PR and is left alone.
	createdBranch := createErr == nil
	dropBranch := func() {
		if createdBranch {
			s.deleteEmptyBranch(ctx, owner, repo, target.Repo, branchName, baseSHA)
		}
	}

	// Get the file SHA on the branch (for updates). Only a 404 means the file is absent: an empty sha makes the
	// write an unconditional overwrite, so a read that failed for another reason must stop here.
	_, fileSHA, err := s.ghClient.Repos.GetFileContent(ctx, owner, repo, tmpl.Destination, branchName)
	if err != nil && !isNotFound(err) {
		rr.Status = "error"
		rr.Error = fmt.Sprintf("reading %s on %s: %v", tmpl.Destination, branchName, err)
		dropBranch()
		return rr
	}

	// Create or update file on branch
	commitMsg := updateMessage(s.commitPrefix(), tmpl.ID, tmpl.Version)
	err = s.ghClient.Repos.CreateOrUpdateFile(ctx, owner, repo, tmpl.Destination, branchName, rendered, fileSHA, commitMsg)
	if err != nil {
		rr.Status = "error"
		rr.Error = fmt.Sprintf("creating/updating file: %v", err)
		dropBranch()
		return rr
	}

	prTitle := updateMessage(s.prTitlePrefix(), tmpl.ID, tmpl.Version)
	prBody := s.prBody(tmpl, src, previousVersion, contentHash)
	pr, status, errMsg := s.upsertPR(ctx, owner, repo, branchName, target.DefaultBranch, prTitle, prBody)
	rr.Status, rr.Error = status, errMsg
	if pr == nil {
		return rr
	}
	rr.PRNumber = pr.Number
	rr.PRURL = pr.URL

	// Close stale PRs if configured
	if s.closeStale() {
		s.closeStalePRs(ctx, owner, repo, target.Repo, []string{tmpl.ID}, pr.Number)
	}

	// Update deployment state
	s.stateMu.Lock()
	s.state.SetTemplateState(target.Repo, tmpl.ID, state.TemplateState{
		Version:         tmpl.Version,
		Hash:            contentHash,
		Timestamp:       time.Now().UTC(),
		PRNumber:        pr.Number,
		PRStatus:        "open",
		PreviousVersion: previousVersion,
		Sections:        managed.names,
		SectionsHash:    managed.hash,
	})
	s.stateMu.Unlock()

	return rr
}

// upsertPR updates the open SyncPullRequest on branch, or opens one against base (SYNCPR-005, SYNCPR-009), and labels
// it (SYNCPR-004). status is "created", "updated" or "error". pr is nil when there is no PR to record: the lookup or
// the update failed, or the PR could not be created. A PR that exists but could not be labeled is returned with
// status "error". Opening or updating it is how sync brings an out-of-date repository up to date (SYNCOP-006).
func (s *Syncer) upsertPR(ctx context.Context, owner, repo, branch, base, title, body string,
) (pr *gh.PullRequest, status, errMsg string) {
	// Find existing PR by its exact head branch. The label is not part of the
	// lookup: a PR whose label request failed must still be found on a retry.
	prLabel := s.cfg.Sync.PRLabel
	existingPRs, err := s.ghClient.PullRequests.List(ctx, owner, repo, &gh.PullRequestListOptions{
		State: "open",
		Head:  owner + ":" + branch,
	})
	if err != nil {
		// Without the lookup an open PR cannot be told apart from none, and
		// creating one could duplicate it (SYNCPR-005). The branch holds the
		// commit, so the next run finds and updates the PR.
		return nil, "error", fmt.Sprintf("listing open PRs: %v", err)
	}

	for _, existing := range existingPRs {
		if existing.Head == branch {
			pr = existing
			break
		}
	}
	if pr != nil {
		// Update existing PR
		err = s.ghClient.PullRequests.Update(ctx, owner, repo, pr.Number, &gh.PullRequestUpdate{
			Title: &title,
			Body:  &body,
		})
		if err != nil {
			return nil, "error", fmt.Sprintf("updating PR: %v", err)
		}
		// A sync PR carries the label (SYNCPR-004): one whose label call failed when it was created, or whose label
		// was removed, gets it back here.
		if !hasLabel(pr.Labels, prLabel) {
			if err := s.ghClient.PullRequests.AddLabels(ctx, owner, repo, pr.Number, []string{prLabel}); err != nil {
				return pr, "error", fmt.Sprintf("PR #%d updated but not labeled %q: %v", pr.Number, prLabel, err)
			}
		}
		return pr, "updated", ""
	}

	// Create new PR
	pr, err = s.ghClient.PullRequests.Create(ctx, owner, repo, &gh.PullRequestCreate{
		Title:  title,
		Body:   body,
		Head:   branch,
		Base:   base,
		Labels: []string{prLabel},
	})
	if err != nil && pr == nil {
		return nil, "error", fmt.Sprintf("creating PR: %v", err)
	}
	if err != nil {
		// The PR exists but could not be labeled (SYNCPR-004). It is an error, so the run fails, but the PR is
		// still recorded in the deployment state, so the next run finds it by its head branch, updates it and
		// labels it instead of creating another.
		return pr, "error", fmt.Sprintf("PR #%d created but not labeled %q: %v", pr.Number, prLabel, err)
	}
	return pr, "created", ""
}

// closeStale reports whether sync closes the PRs a new or updated one replaces (close-stale-prs, default true).
func (s *Syncer) closeStale() bool {
	return s.cfg.Sync.CloseStalePRs != nil && *s.cfg.Sync.CloseStalePRs
}

// refreshPRStatus brings a recorded pr_status up to date once the target is
// in sync: the PR has usually been merged by then, but the state only ever
// recorded "open" at creation time (GH #56). Only "merged" is terminal; an
// unmerged "closed" PR can be reopened and merged later, so it is looked up
// again. Best-effort: a lookup failure leaves the state as it was. It returns
// the status the state holds afterwards, and the PR it looked up (nil when it
// looked none up).
func (s *Syncer) refreshPRStatus(ctx context.Context, owner, repo, fullName, templateID string, prev *state.TemplateState) (string, *gh.PullRequest) {
	if prev == nil || prev.PRNumber == 0 || prev.PRStatus == "merged" || prev.PRStatus == prSuperseded {
		if prev == nil {
			return "", nil
		}
		return prev.PRStatus, nil
	}
	pr, err := s.ghClient.PullRequests.Get(ctx, owner, repo, prev.PRNumber)
	if err != nil || pr == nil {
		return prev.PRStatus, nil
	}
	status := pr.State // "open" or "closed"
	if pr.State == "closed" && pr.Merged {
		status = "merged"
	}
	if status == prev.PRStatus {
		return status, pr
	}
	// Update the record as it is now, not prev: another template's PR may have superseded this one since prev was
	// read (closeStalePRs), and the GitHub status "closed" must not hide that sync closed it.
	s.stateMu.Lock()
	cur := s.state.GetTemplateState(fullName, templateID)
	if cur != nil && cur.PRNumber != prev.PRNumber {
		// The record already names another PR: this status is not its.
		s.stateMu.Unlock()
		return status, pr
	}
	if cur != nil && cur.PRStatus == prSuperseded {
		s.stateMu.Unlock()
		return prSuperseded, pr
	}
	updated := *prev
	if cur != nil {
		updated = *cur
	}
	updated.PRStatus = status
	s.state.SetTemplateState(fullName, templateID, updated)
	s.stateMu.Unlock()
	sslog.L().Info("deployment state: pull request status updated",
		"operation", "sync", "repo", fullName, "template_id", templateID, "pr", prev.PRNumber, "pr_status", status)
	return status, pr
}

// repairPRLabel gives a recorded sync PR that is still open its label back when it lacks it (SYNCPR-004): its label
// call failed when it was created, or the label was removed. There may be nothing new to propose. A failure makes
// rr an error. status and pr are what refreshPRStatus returned; pr is nil when it looked none up.
func (s *Syncer) repairPRLabel(ctx context.Context, owner, repo, status string, pr *gh.PullRequest, rr *RepoResult) {
	label := s.cfg.Sync.PRLabel
	if status != "open" || pr == nil || hasLabel(pr.Labels, label) {
		return
	}
	rr.PRNumber = pr.Number
	rr.PRURL = pr.URL
	if err := s.ghClient.PullRequests.AddLabels(ctx, owner, repo, pr.Number, []string{label}); err != nil {
		rr.Status = "error"
		rr.Error = fmt.Sprintf("PR #%d not labeled %q: %v", pr.Number, label, err)
	}
}

// recordInSync records that the default branch already carries the rendered content, so the hash gate and the
// monitor agree with the repository. A recorded PR number and status are kept: they describe a PR, not the file.
// A record written before SectionsHash existed is rewritten once to gain it.
func (s *Syncer) recordInSync(fullName string, tmpl config.TemplateConfig, contentHash string, managed managedSections) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	entry := state.TemplateState{
		Version: tmpl.Version, Hash: contentHash, Sections: managed.names, SectionsHash: managed.hash,
		Timestamp: time.Now().UTC(),
	}
	if cur := s.state.GetTemplateState(fullName, tmpl.ID); cur != nil {
		if cur.Hash == contentHash && cur.Version == tmpl.Version && cur.SectionsHash == managed.hash &&
			slices.Equal(cur.Sections, managed.names) {
			return
		}
		entry.PRNumber = cur.PRNumber
		entry.PRStatus = cur.PRStatus
		entry.PreviousVersion = cur.PreviousVersion
	}
	s.state.SetTemplateState(fullName, tmpl.ID, entry)
}

// managedSections names the sections a marker template manages and hashes them in the render. Drift checks
// compare the hash instead of the whole file. Both are empty for other strategies and for a template without
// sections.
type managedSections struct {
	names []string
	hash  string
}

// An error means the template's markers are malformed, or the render holds one of its sections unreadably (a
// duplicated section in the existing file, of which the marker strategy replaces only the first). Recording only the
// whole-file hash then would bring back drift for every edit outside the sections, so the repo is reported instead.
func markerSections(tmpl config.TemplateConfig, templateContent, rendered []byte) (managedSections, error) {
	if template.Strategy(tmpl.Strategy) != template.StrategyMarker {
		return managedSections{}, nil
	}
	names, err := template.SectionNames(templateContent)
	if err != nil {
		return managedSections{}, err
	}
	if len(names) == 0 {
		return managedSections{}, nil
	}
	sum, ok := template.SectionsHash(rendered, names)
	if !ok {
		return managedSections{}, fmt.Errorf("the managed sections %v are not each present exactly once with "+
			"matching STEERSPEC markers in %s; fix the markers by hand", names, tmpl.Destination)
	}
	return managedSections{names: names, hash: sum}, nil
}

func (s *Syncer) loadState(ctx context.Context) (*state.DeploymentState, string, error) {
	data, sha, err := s.ghClient.Repos.GetFileContent(ctx, s.centralOwner, s.centralRepo, ".steerspec/deployment-state.json", "")
	if err != nil {
		return nil, "", err
	}
	ds, err := state.Load(data)
	return ds, sha, err
}

func (s *Syncer) saveState(ctx context.Context) error {
	// Save restamps updated_at, so an unchanged state would still differ from
	// the stored file and add a commit to the central repo on every run.
	if s.stateLoaded != "" {
		if fp, err := s.state.Fingerprint(); err == nil && fp == s.stateLoaded {
			sslog.L().Debug("deployment state unchanged, not committing", "operation", "sync")
			return nil
		}
	}
	data, err := s.state.Save()
	if err != nil {
		return fmt.Errorf("serializing state: %w", err)
	}
	msg := s.commitPrefix() + ": update deployment state"
	err = s.ghClient.Repos.CreateOrUpdateFile(ctx, s.centralOwner, s.centralRepo, ".steerspec/deployment-state.json", "", data, s.stateSHA, msg)
	if err != nil && isRuleRejection(err) {
		return fmt.Errorf("deployment state not saved: a ruleset or branch protection on the default branch of %s/%s "+
			"rejected the commit; allow the identity running sync to bypass it "+
			"(docs/configuration.md, \"Writing the deployment state\"): %w", s.centralOwner, s.centralRepo, err)
	}
	return err
}

// deleteEmptyBranch deletes a sync branch this run created when no file was written to it. The branch is deleted
// only while its head is still baseSHA, the commit it was created at: a concurrent run that found the branch
// already there may have committed to it, or opened a PR on it, since. A failure is logged and otherwise ignored:
// the sync result already reports the write error.
func (s *Syncer) deleteEmptyBranch(ctx context.Context, owner, repo, fullName, branch, baseSHA string) {
	head, err := s.ghClient.Repos.GetBranchSHA(ctx, owner, repo, branch)
	if err != nil || head != baseSHA {
		sslog.L().Warn("sync branch not deleted: it moved since this run created it, or its head could not be read",
			"operation", "sync", "repo", fullName, "branch", branch, "head", head, "base", baseSHA, "err", err)
		return
	}
	if err := s.ghClient.PullRequests.DeleteBranch(ctx, owner, repo, branch); err != nil {
		sslog.L().Warn("could not delete the empty sync branch",
			"operation", "sync", "repo", fullName, "branch", branch, "err", err)
	}
}

// legacyTitlePrefix is the title prefix earlier releases generated
// ("[SteerSpec] Update <template-id>"). closeStalePRs still recognises it so
// PRs opened by an older release are closed when a newer version PR
// supersedes them (SYNCPR-007).
const legacyTitlePrefix = "[SteerSpec] Update "

func (s *Syncer) commitPrefix() string {
	if p := s.cfg.Sync.CommitPrefix; p != "" {
		return p
	}
	return config.DefaultCommitPrefix
}

func (s *Syncer) prTitlePrefix() string {
	if p := s.cfg.Sync.PRTitlePrefix; p != "" {
		return p
	}
	return config.DefaultPRTitlePrefix
}

// updateMessage builds the conventional-commit subject shared by sync commits
// and PR titles: "<prefix>: update <template-id> to <version>".
func updateMessage(prefix, templateID, version string) string {
	return fmt.Sprintf("%s: update %s to %s", prefix, templateID, version)
}

// isSyncPRForTemplate reports whether a PR title was generated for templateID,
// in either the current format under prefix or the legacy "[SteerSpec] Update"
// format. The current form matches up to and including " to " so that
// "claude-md" does not claim PRs for "claude-md-extra".
func isSyncPRForTemplate(title, prefix, templateID string) bool {
	if strings.HasPrefix(title, prefix+": update "+templateID+" to ") {
		return true
	}
	// The legacy form ends at the template ID or continues after a space, so
	// "claude-md" does not claim "[SteerSpec] Update claude-md-extra".
	rest, ok := strings.CutPrefix(title, legacyTitlePrefix+templateID)
	return ok && (rest == "" || strings.HasPrefix(rest, " "))
}

// serverURL is the web (not API) base of the GitHub instance, used for links
// in PR bodies. Actions sets GITHUB_SERVER_URL; outside Actions github.com is
// assumed.
func serverURL() string {
	if u := os.Getenv("GITHUB_SERVER_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return "https://github.com"
}

// prBody renders the SyncPullRequest body. SYNCPR-003 requires the previous
// version, the new version, a changelog and a diff link. Templates are not
// tagged in the central repo, so the changelog is the template source's commit
// history there and the diff link points at the source as rendered; the diff
// of the rendered result is the PR itself.
func (s *Syncer) prBody(tmpl config.TemplateConfig, src templateSource, previousVersion, contentHash string) string {
	var b strings.Builder
	b.WriteString("## SteerSpec Sync\n\n")
	writeTemplateSection(&b, tmpl, src, previousVersion, contentHash)
	b.WriteString("This PR was automatically generated by SteerSpec Sync. Edits to the managed file are overwritten ")
	b.WriteString("by the next sync; drift is reported by `strspc monitor`.\n")
	return b.String()
}

// bundleBody renders the body of a repo-mode SyncPullRequest: one section per template, each with the fields of
// SYNCPR-003 (SYNCPR-011).
func bundleBody(members []bundleMember) string {
	var b strings.Builder
	b.WriteString("## SteerSpec Sync\n\n")
	fmt.Fprintf(&b, "Updates %d templates in this repository.\n\n", len(members))
	for _, m := range members {
		fmt.Fprintf(&b, "### %#q\n\n", m.tmpl.ID)
		writeTemplateSection(&b, m.tmpl, m.r.src, m.r.previousVersion, m.r.contentHash)
	}
	b.WriteString("This PR was automatically generated by SteerSpec Sync. Edits to the managed files are overwritten ")
	b.WriteString("by the next sync; drift is reported by `strspc monitor`.\n")
	return b.String()
}

// writeTemplateSection writes what SYNCPR-003 requires for one template: its previous and new versions, a changelog
// and a diff link.
func writeTemplateSection(b *strings.Builder, tmpl config.TemplateConfig, src templateSource,
	previousVersion, contentHash string,
) {
	previous := "none (first deployment)"
	if previousVersion != "" {
		previous = fmt.Sprintf("%#q", previousVersion)
	}
	sourceRepo := fmt.Sprintf("%s/%s/%s", serverURL(), src.owner, src.repo)
	sourcePath := escapePath(src.path)

	fmt.Fprintf(b, "Updates %#q from template %#q in [%s/%s](%s).\n\n",
		tmpl.Destination, tmpl.ID, src.owner, src.repo, sourceRepo)
	b.WriteString("| | |\n|---|---|\n")
	fmt.Fprintf(b, "| Previous version | %s |\n", previous)
	fmt.Fprintf(b, "| New version | %#q |\n", tmpl.Version)
	fmt.Fprintf(b, "| Content hash | %#q |\n\n", contentHash)
	fmt.Fprintf(b, "- **Changelog:** [commit history of %#q](%s/commits/HEAD/%s)\n", src.path, sourceRepo, sourcePath)
	fmt.Fprintf(b, "- **Diff:** [template source](%s/blob/HEAD/%s); the rendered change is this PR's **Files changed** tab\n\n",
		sourceRepo, sourcePath)
}

// baselineVersion is the version a sync PR reports as previous (SYNCPR-003).
// State records the proposed version as soon as the PR is opened, so when the
// state already holds tmpl.Version (a forced re-run of the same open PR) the
// baseline is the one recorded with it, not the proposed version itself.
func baselineVersion(prev *state.TemplateState, proposed string) string {
	if prev == nil {
		return ""
	}
	if prev.Version == proposed && prev.PreviousVersion != "" {
		return prev.PreviousVersion
	}
	return prev.Version
}

// escapePath percent-encodes each segment of a repository path for use in a
// URL, keeping the "/" separators: spaces, "#" and "?" in a template source
// would otherwise break the Markdown link or be read as a fragment or query.
func escapePath(p string) string {
	segs := strings.Split(p, "/")
	for i, seg := range segs {
		segs[i] = url.PathEscape(seg)
	}
	return strings.Join(segs, "/")
}

// isSyncBranchForTemplate reports whether head is the branch of a sync PR for
// templateID: "steerspec-sync/<template-id>/<version>", whatever title prefix
// was configured when the PR was opened. Template IDs may contain "/", so the
// remainder after the prefix must be exactly one version segment: "guide"
// must not claim "steerspec-sync/guide/team/1.0.0" (template "guide/team").
func isSyncBranchForTemplate(head, templateID string) bool {
	rest, ok := strings.CutPrefix(head, "steerspec-sync/"+templateID+"/")
	// A version is a semver and always holds a ".": a template with id "repo" does not claim a bundle branch.
	return ok && rest != "" && !strings.Contains(rest, "/") && !isBundleBranch(head)
}

// getBaseSHA resolves the branch a sync branch should be cut from to a commit
// SHA. When no branch is known for the target, it falls back to whatever the
// repository reports as its default.
func (s *Syncer) getBaseSHA(ctx context.Context, owner, repo, branch string) (string, error) {
	if branch == "" {
		var err error
		branch, err = s.ghClient.Repos.GetDefaultBranch(ctx, owner, repo)
		if err != nil {
			return "", fmt.Errorf("resolving default branch: %w", err)
		}
	}
	return s.ghClient.Repos.GetBranchSHA(ctx, owner, repo, branch)
}

// closeStalePRs closes the open sync PRs that currentPR replaces (SYNCPR-010): every repo-mode PR other than
// currentPR, and every per-template PR for one of templateIDs, the templates currentPR carries. In template mode
// that is the other versions' PRs for the template and every bundle; in repo mode it is the older bundles and the
// per-template PRs for the templates the bundle carries. They are found by head branch or generated title, not by
// label: a PR whose label failed to apply or was removed is still a stale PR.
//
// A closed bundle may also carry templates currentPR does not, whose records still name it. They are marked
// superseded, so the next run proposes them again instead of reporting a PR closed without merging.
func (s *Syncer) closeStalePRs(ctx context.Context, owner, repo, fullName string, templateIDs []string, currentPR int) {
	prs, err := s.ghClient.PullRequests.List(ctx, owner, repo, &gh.PullRequestListOptions{
		State: "open",
	})
	if err != nil {
		sslog.L().Warn("could not list open PRs to close stale ones",
			"operation", "sync", "repo", fullName, "template_ids", templateIDs, "err", err)
		return
	}
	prefix := s.prTitlePrefix()
	for _, pr := range prs {
		if pr.Number == currentPR || !replaces(pr, prefix, templateIDs) {
			continue
		}
		if err := s.ghClient.PullRequests.Close(ctx, owner, repo, pr.Number); err != nil {
			sslog.L().Warn("could not close stale sync PR",
				"operation", "sync", "repo", fullName, "pr_number", pr.Number, "err", err)
			continue
		}
		s.supersede(fullName, pr.Number)
	}
}

// replaces reports whether a new or updated sync PR carrying templateIDs replaces pr: pr is a bundle, or a
// per-template PR for one of them. The head branch is stable across title-prefix changes; the title match keeps
// closing PRs whose branch was named by an older release.
func replaces(pr *gh.PullRequest, prefix string, templateIDs []string) bool {
	if isBundleBranch(pr.Head) {
		return true
	}
	for _, id := range templateIDs {
		if isSyncBranchForTemplate(pr.Head, id) || isSyncPRForTemplate(pr.Title, prefix, id) {
			return true
		}
	}
	return false
}

// prSuperseded is the pr_status of a record whose sync PR sync itself closed as stale (SYNCPR-010). Unlike "closed",
// which a person may have decided, it does not stop the next run from proposing the template again.
const prSuperseded = "superseded"

// supersede marks the records of fullName that name PR number as superseded. The PR that replaced it records its own
// templates afterwards, so only templates it does not carry keep the mark.
func (s *Syncer) supersede(fullName string, number int) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	for id, ts := range s.state.Repositories[fullName] {
		if ts.PRNumber == number && ts.PRStatus != "merged" {
			ts.PRStatus = prSuperseded
			s.state.SetTemplateState(fullName, id, ts)
		}
	}
}

func filterTargets(targets []registry.ResolvedTarget, filter registry.Filter) []registry.ResolvedTarget {
	var filtered []registry.ResolvedTarget
	for _, t := range targets {
		if filter.Match(t.Repo) {
			filtered = append(filtered, t)
		}
	}
	return filtered
}

func filterTemplates(templates []config.TemplateConfig, filter registry.Filter) []config.TemplateConfig {
	var filtered []config.TemplateConfig
	for _, t := range templates {
		if filter.Match(t.ID) {
			filtered = append(filtered, t)
		}
	}
	return filtered
}

func shouldApplyTemplate(target registry.ResolvedTarget, templateID string) bool {
	if len(target.IncludeTemplates) > 0 {
		for _, id := range target.IncludeTemplates {
			if id == templateID {
				return true
			}
		}
		return false
	}
	for _, id := range target.ExcludeTemplates {
		if id == templateID {
			return false
		}
	}
	return true
}

// isNotFound reports whether err is a GitHub API 404.
func isNotFound(err error) bool {
	var apiErr *gh.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

// isAlreadyExists reports whether err is the GitHub API's "Reference already
// exists" response. Branch creation is idempotent from the caller's point of
// view: on every run after the first, the sync branch is already there.
//
// The status alone is not enough to decide that. git/refs answers 422 for any
// validation failure — an invalid ref name, or a base SHA that does not resolve
// — and tolerating those would put us back where GH #31 started, with later
// steps running against a branch that was never created. So the message has to
// match as well.
func isAlreadyExists(err error) bool {
	var apiErr *gh.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	return strings.Contains(strings.ToLower(apiErr.Message), "already exists")
}

// isRuleRejection reports whether err is GitHub refusing a commit because of a ruleset ("Repository rule
// violations found") or classic branch protection ("Protected branch update failed").
func isRuleRejection(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "repository rule violation") || strings.Contains(msg, "protected branch")
}

func splitRepo(fullName string) (owner, repo string) {
	parts := strings.SplitN(fullName, "/", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return fullName, ""
}

// hasLabel reports whether labels holds label; GitHub label names are case-insensitive.
func hasLabel(labels []string, label string) bool {
	return slices.ContainsFunc(labels, func(l string) bool { return strings.EqualFold(l, label) })
}
