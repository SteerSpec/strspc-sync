# Configuration

All configuration lives in `steerspec-sync.yml`.
See [quickstart/steerspec-sync.yml](quickstart/steerspec-sync.yml) for an example
and the `SYNCCFG` entity in
[`rules/` at v0.4.1](https://github.com/SteerSpec/strspc-sync/blob/v0.4.1/rules/SYNCCFG.json) for the specification
of every key.

The top-level `version` is the config schema version and must be a full semver such as
`"1.0.0"`; `"1.0"` or `"v1"` fail validation. Template `version`s follow the same format.
`MAJOR.MINOR.PATCH` only: no leading zeros (`"01.0.0"`), pre-release (`"1.0.0-rc.1"`) or build
(`"1.0.0+build"`) suffix.

## Authentication

The `token` input defaults to the workflow's own `GITHUB_TOKEN`, which is scoped to the
repository running the workflow and cannot open pull requests anywhere else — so pass a
PAT (or a GitHub App installation token) with `contents` and `pull_requests` write access on
every target repo. For `auth.method: github-app`, pass `app-id` and `private-key` instead.
`auth.installation-id` is optional: without it, strspc looks up the App's installation on the
organization of the first `targets.include` pattern only. An installation token covers one
organization, so with `github-app` keep the targets in that organization.

For production, prefer `github-app`: installation tokens get higher rate limits than a PAT,
and changes are attributed to the App in the audit log rather than to a person.

Credentials never go in `steerspec-sync.yml` as `${{ secrets.X }}`: the file is not workflow
YAML. Leave them out and let the action pass them as environment variables — `GITHUB_TOKEN`
for `github-token`, `STEERSPEC_APP_ID` and `STEERSPEC_PRIVATE_KEY` for `github-app`.

## Central repository

`central-repo` (`owner/repo`) names the repository that holds the templates and the deployment
state. Without it, strspc uses `GITHUB_REPOSITORY`, the repository running the workflow.

## Templates

Each entry of `templates`:

| Key | Description |
| --- | --- |
| `id` | Required. Unique template identifier. |
| `version` | Required. Template version, a full semver such as `"1.2.0"`. |
| `type` | Required. `claude-md`, `skill`, `agent`, `config` or `custom`. |
| `source` | Path in the central repo, or `owner/repo:path` in another repo. |
| `sources` | Source per target visibility (`public`, `internal`, `private`); `source` is the fallback. |
| `destination` | Required. Path in the target repo, relative to its root. |
| `strategy` | Required. `mustache`, `marker` or `full-replace`. |
| `variables` | Variables for this template. |

A template needs `source`, `sources` or both.

## Targets

| Key | Description |
| --- | --- |
| `include` | Required. `owner/glob` patterns of the repositories to sync, such as `my-org/*`. |
| `exclude` | `owner/glob` patterns of repositories to leave out; wins over `include` and `topics`. |
| `topics` | GitHub topics; a repository that carries one is a target if its organization is named in `include`. |
| `overrides` | Per-repository settings, each naming its repository in `repo` (`owner/repo`). |

An override can set:

| Key | Description |
| --- | --- |
| `default-branch` | Base branch of the repository's sync pull requests, instead of its default branch. |
| `variables` | Variables for this repository; they replace global and template `variables` of the same name. |
| `include-templates` | Template IDs: only these are synced to the repository. |
| `exclude-templates` | Template IDs not synced to the repository. |

Variables are merged in this order, later winning: global `variables`, the template's own `variables`,
the override's `variables`, then the built-ins `repo_name`, `repo_owner` and `repo_full_name`.

The configuration is rejected when an override sets both `include-templates` and `exclude-templates`,
or names a template ID that `templates` does not define. An override whose `repo` matches no repository
that `targets` resolves to is logged as a warning.

The snake_case keys `default_branch`, `include_templates` and `exclude_templates` of earlier releases
are still accepted, with a deprecation warning; setting a key under both spellings is an error.

Sync commits files through the GraphQL `createCommitOnBranch` mutation, which GitHub signs for
every token type, so its commits pass rulesets that require verified signatures with a PAT as
well as with an App. Files are written with mode `100644`.

### Writing the deployment state

Target repos are only ever changed through pull requests. The deployment state is not:
`.steerspec/deployment-state.json` is committed straight to the central repo's default branch
after every sync. If a ruleset or branch protection on that branch requires pull requests or
status checks, the identity running sync must be allowed to bypass it, for example by adding the
GitHub App as a bypass actor (`always`) on that ruleset. Otherwise the run fails with
`deployment state not saved: ... rejected the commit` and records nothing, so the next run
proposes the same changes again.

## Pull requests

These `sync` keys shape the pull requests sync opens. See
[Reviewing and merging sync pull requests](how-it-works.md#reviewing-and-merging-sync-pull-requests) for how many to
expect and how to merge them.

| Key | Default | Description |
| --- | --- | --- |
| `pr-label` | `steerspec-sync` | Label added to every sync pull request. |
| `close-stale-prs` | `true` | Closes the open pull requests a new one replaces: older versions, the other mode's. |
| `pr-grouping` | `template` | `template`: one pull request per template in each repo. `repo`: one per repo. |
| `commit-prefix` | `chore(steerspec-sync)` | Conventional-commit `type(scope)` of the commit messages. |
| `pr-title-prefix` | `chore(steerspec-sync)` | The same for pull request titles. |
