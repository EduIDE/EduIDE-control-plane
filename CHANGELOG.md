# Changelog

All notable changes to the EduIDE control plane. One tag `vX.Y.Z` versions the images, both charts, the OpenAPI spec and the TypeScript client (see `.claude/skills/release/SKILL.md`).

## [Unreleased]

EduIDE gains **announcements**: administrators publish a message such as a maintenance window at runtime, and everyone who opens EduIDE sees it, optionally also in running IDEs.

### For users

#### Students

- **Announcements on the landing page.** A banner at the top of every page, also before signing in, shows the current announcements with an optional "More" link. A banner with a maintenance window shows the time in your time zone and turns to a warning color 24 hours before it starts and during it. Close a banner with the close button; it comes back when the warning phase starts or when an administrator shows the announcement as new.
- **Notices in the IDE.** For announcements marked for IDEs, a running IDE shows a notice 30 minutes before a maintenance window starts (to all running sessions), and an IDE that starts in the 24 hours before the window or during it shows the notice at start. An announcement without a maintenance window is shown when the IDE starts during the display window or when the announcement begins. Each session gets at most two notices per announcement revision (start and soon).

#### Administrators

- **Admin page "Announcements".** Create, edit and delete announcements in the admin panel: text, optional link, display window of at most 30 days, optional maintenance window, "also show in running IDEs", and on edit "show as new" (shows the banner again and notifies IDEs again). The page shows who last changed an entry; admins appear by name there and nowhere else (ADR 0025).
- The public `GET /api/v1/status` rate limit is 1000 requests per minute per IP, because every open landing page tab polls it every 60 s. The count "sent to" in the admin panel is the number of sessions that exist now and got a notice for the current revision; it shrinks when sessions end.
- At most 20 announcements exist at a time; the control plane chart adds a `ResourceQuota` for it, so the account that installs the chart needs the right to create one.
- The announcement text is plain text everywhere. The IDE extension escapes Markdown, and a text with the Markdown link syntax `](` is refused: use the link field. The operator deletes an announcement 7 days after its display window ended.
- `GET /api/v1/status` stays a measured health summary. An announced maintenance does not change `overall`, and starts are not blocked.
- Every change writes one log line of the service with the action, the announcement, its revision, the admin and the changed fields.
- **Upgrade order:** the CRD chart first, because of the new CRD `Announcement`, then the control plane chart per deployment (the service and operator Roles gain the rights for it), then the landing page chart. IDE images need the new `eduide-session` extension to show the maintenance time and the link; older ones show the plain text once per IDE load. An IDE with `eduide-session` older than 0.4.0 shows a notice with a repeated message only once per IDE load.
- The REST API gained additive endpoints and fields: `/admin/announcements` (list, create, update, delete), the problem code `announcement-limit-reached`, and `announcements` in `GET /api/v1/status`. The agent protocol `Notice` gained optional `id`, `link`, `eventStartsAt`, `eventEndsAt`.

### Fixes

- **The favicon is no longer squashed.** The landing page linked the tall logo PNG as its icon, which the browser squeezed into a square. It now links a square `favicon.svg` and a `favicon.ico` with the EduIDE logo, which also replaces the old Theia icon in `favicon.ico`.

### Security

- Go 1.27.5 and `golang.org/x/net` 0.64.0, which fix GO-2026-7051 and GO-2026-7052 (HTTP/2).
- The landing page builds with Vite 8.3.8, which fixes GHSA-p4f5-76q4-ffq7 (remote code execution through a network-exposed dev server; the production image serves built files only).

## [3.2.0] - 2026-12-07

EduIDE 3.2.0 makes the landing page installable as an app, shows the release version in its footer, and fixes switching accounts.

### For users

#### Students

- **Install EduIDE as an app.** The browser offers to install the landing page as an app. In the installed app window the browser hands Ctrl/Cmd+W, +N and +Shift+T to the IDE, which closes a file, creates a file and reopens a closed file with them; sessions open in the same window.
- **Switching accounts works.** After signing out and in with another account, opening a session no longer answers `403 Access denied`. authz restarts the login once when such a browser opens a session page and picks up the new account. A login that stays the same account still ends in a 403, now with a page that names the cause and links the sign-out of the instance host.
- **The footer shows the version.** Every page, also without signing in, reads "EduIDE 3.2.0" instead of "EduIDE".

#### Administrators

- The `eduide-landing-page` chart fills `footerLinks.attribution.version` of `config.json` with `image.tag`, else the chart appVersion. A value set in `config.footerLinks.attribution.version` still wins, and an empty value hides the version.
- "Sign out" on the landing page can take the instance host with it. Set `config.instanceHost` of the `eduide-landing-page` chart to the instance host; the landing page then signs out there first and only then at Keycloak, so no login stays behind in the browser.
- Requests from inside a running IDE are answered straight away and never restart a login (ADR 0024).
- The static server of the landing page serves `.webmanifest` as `application/manifest+json`.
- **Upgrade order** as before: the CRD chart first, then the control plane chart per deployment. The CRDs and the REST API did not change.

### Security

- Landing page: dompurify 3.5.1, which closes a `SAFE_FOR_TEMPLATES` bypass (GHSA-hrxw-jjj6-2g2j, high). The landing page sanitizes only the legal Markdown of the deployment and does not use `SAFE_FOR_TEMPLATES`, so it was not exploitable here.

### Other

- Docs: the approval note for older images and the sign of `maxInstances` in the pool-empty runbook are corrected.

## [3.1.1] - 2026-12-03

EduIDE 3.1.1 fixes Git accounts for GitHub: a connected account no longer stops working eight hours after it was connected.

### For users

#### Students

- **Your GitHub account stays connected.** With some GitHub setups the repository list showed "The repositories could not be loaded" and Git commands were refused eight hours after connecting, until you disconnected and connected again. This no longer happens.

#### Administrators

- **Who is affected.** Deployments with a GitHub provider whose OAuth app issues expiring access tokens (eight hours, with a refresh token). The service now refreshes such a token like a GitLab token. Accounts connected before the upgrade work again without a reconnect, as long as their refresh token is still valid (six months).
- A refresh token that GitHub no longer accepts removes the account, and the user is asked to connect again.
- **Upgrade order** as before: the CRD chart first, then the control plane chart per deployment. The CRDs and the REST API did not change.

### Development

- `release.yml` creates the GitHub Release for a tag after the charts, with the `CHANGELOG.md` section of the version as notes (`hack/release-notes.sh`); a release candidate becomes a prerelease.
- Release notes are grouped by reader: users by role, security, dependencies, development, other (skill `release`).

## [3.1.0] - 2026-12-02

EduIDE 3.1.0 brings **Git accounts**: users connect their GitHub or GitLab account once and then start sessions from their own private repositories, without typing a token in the IDE. The feature is experimental and off until an administrator configures a Git provider.

The version jumps from 0.2.5 to 3.1.0, so the control plane, the IDE images and the EduIDE chart carry the same version from now on.

### For users

#### Students

- **Connect a Git account.** The profile menu on the landing page has a new entry "Git accounts". Connect GitHub or GitLab there once; disconnect at any time, which also revokes the access at the Git host.
- **Start from your own repositories.** The landing page lists the repositories of the connected account, newest first, with a search field. A click starts a session with that repository.
- **Clone and push without a token.** In a session, `git clone`, `git pull` and `git push` work for the repository the session was started with. Your access token never reaches the session.
- **Approve further repositories.** When a session needs another private repository, the IDE shows a notice with an "Approve" button. You confirm on the landing page, and the Git command works when you repeat it. An approval holds for that one session.
- **Clear messages.** Git explains in plain words what is missing: connect an account, no access to the repository, or approve the repository.
- Commits use the name and the no-reply address of the connected account.
- The repository list and the "Git accounts" dialog carry an "Experimental" tag. Git LFS is not supported yet.

#### Instructors

- A start link with a private repository (`?gitUri=...`) now works for students who connected their account. The landing page checks the access before the start and tells the student what to do.
- A start link without a template lets the student pick one.
- Landing page texts follow the EduIDE glossary: "session" and "template" instead of "environment", "Temporary session" instead of "Temporary workspace", "Starter projects" instead of "Project templates".

#### Administrators

- **Off by default.** Nothing changes for a deployment without `config.gitAccounts.providers`: no new workload, no new NetworkPolicy, and an upgrade replaces no idle instance.
- **Setup.** Register an OAuth application at the Git host (redirect URI `https://<service host>/git/callback`), store its client secret in a Secret and add the provider to the values. Guide: [Git accounts for administrators](https://eduide.github.io/Docs/admins/platform/git-accounts).
- **New workload `git-proxy`** (2 replicas, PodDisruptionBudget, own NetworkPolicies), deployed only with a provider. It carries Git traffic from sessions to the provider hosts. Runbook: [docs/operations/git-proxy.md](https://github.com/EduIDE/EduIDE-control-plane/blob/v3.1.0/docs/operations/git-proxy.md).
- **Approval mode.** `config.gitAccounts.approval.mode` is `off`, `read` or `write` (default `write`), with at most 20 repositories per session.
- **Unused accounts expire.** An account that no session used for `inactivityExpiry` (default 90 days) is revoked at the Git host and deleted.
- **Self-hosted Git hosts** with a private CA are supported (`caConfigMapRef`).
- **Metrics** `eduide_gitproxy_requests_total`, `eduide_gitproxy_bytes_total` and `eduide_gitproxy_upstream_seconds`; the public status lists the configured providers.
- **Keycloak.** The installation guide now requires two clients with exact redirect URIs (a public one for the landing page, a confidential one for the gateway) and describes how to migrate from one shared client.
- **IDE images.** The "Approve" button in the IDE needs IDE images 3.1.0 (extension `eduide-session` 0.3.0). Older images do not route Git through the proxy and use no Git account at all.
- **Upgrade order** as before: the CRD chart first, then the control plane chart per deployment. The CRDs did not change.

### Security

- The access token of a user stays in the control plane, encrypted, in one Secret per user and provider. It never reaches a session pod, the IDE or a log.
- A session can use the token only for the repository it was started with and for repositories the user approved. Other repositories are read anonymously, and a push to them is refused.
- Nothing is approved without a click on "Allow" on the landing page. A session cannot approve a repository for itself.
- The internal check between `git-proxy` and the service needs its own secret (rotation without a restart) and is reachable only from `git-proxy`.
- The chart refuses to render a provider with NetworkPolicies switched off, unless `networkPolicy.allowDisabledWithGit` is set on purpose.
- Requests are rate limited per client, per session and per user. A stalled transfer is cut after 5 minutes without a moved byte and counts as aborted.
- Disconnecting an account or removing an approval takes effect within 5 seconds.
- Design and assumptions: [ADR 0023](https://github.com/EduIDE/EduIDE-control-plane/blob/v3.1.0/docs/adr/0023-git-accounts-and-git-proxy.md).

### Dependencies

- Build tooling of the landing page and of the IDE extension: `minimatch` 11.0.10 and `cross-spawn` 7 (Dependabot alerts; build time only, not part of the images).

### Development

- REST API 1.2.0 (additive): Git endpoints for providers, connect, callback, repository list, preflight and repository approval.
- Agent API: route `/git/<host>/...`, `GET /v1/git/hosts` and the notice kind `git-approval`.
- New image `git-proxy`; extension `eduide-session` 0.3.0.
- E2E: a fake Git provider (GitHub and GitLab behaviour), the Go test `TestGitAccounts` and the browser test `git-accounts.spec.ts`.
- Release candidates: a tag `vX.Y.Z-rc.N` on `main` publishes images and charts `X.Y.Z-rc.N`.
- Developer page [docs/development/git-accounts.md](https://github.com/EduIDE/EduIDE-control-plane/blob/v3.1.0/docs/development/git-accounts.md).

### Other

- A saved workspace records its last use once when a session ends, not twice.

Every change in detail: [CHANGELOG.md](https://github.com/EduIDE/EduIDE-control-plane/blob/v3.1.0/CHANGELOG.md).

## [0.2.5] - 2026-11-25

### Fixed

- Operator: the late start phases from the IDE milestones (`browser_connect` to `ide_usable` in `eduide_session_phase_seconds`, usage metric M4) are recorded without tracing too; before, installations without an OTLP endpoint had no M4 data
- Usage archive docs: the copy command leaves out `lost+found`

### Compatibility

- CRD and API version `v1alpha1` / `v1`, unchanged; no chart value changes.

## [0.2.4] - 2026-11-24

### Added

- Usage archive: `usageArchive.enabled` in the control plane chart adds a daily CronJob and a kept PersistentVolumeClaim; `usage-export --archive` writes every `eduide:usage:*` sample of a day as gzipped OpenMetrics (loadable with `promtool`) and catches up missed days, so the usage data outlives the Prometheus retention
- Alert `EduIDEUsageArchiveStale` when the usage archive has not succeeded for 36 hours
- Image `usage-export`

### Compatibility

- CRD and API version `v1alpha1` / `v1`, unchanged. The CRD chart has no changes; upgrade it first as always, then the control plane chart per deployment. `usageArchive` is off by default.

## [0.2.3] - 2026-11-21

### Added

- `usage-export`: command that writes aggregated, anonymous usage data (weekly CSV, context, README; schema version 2) from Prometheus, with a small-cell rule and an identifier check (`docs/operations/usage-export.md`)
- Recording rules `eduide:usage:*` in the control plane chart, rendered with `monitoring.rules.enabled`; `usage-export` and the board read only these series
- Grafana board "EduIDE usage" with one row per usage metric M1 to M7, shipped in the dashboard ConfigMap (`monitoring.dashboard.enabled`)
- Usage rules for restarts and OOM kills of IDE pods (`eduide:usage:ide_restarts_5m`, `eduide:usage:ide_oom_kills_5m`) and installation-wide launch peaks and running sessions

### Changed

- Config `agent.imagePullPolicy` (optional): the operator sets it on the agent container of session pods. The chart fills it from `image.pullPolicy` when that is not `IfNotPresent`, so a test deployment with a mutable `pr-<N>` tag and `Always` no longer keeps an old agent on cached nodes. Without it nothing changes; when it is set or changed, idle instances are replaced
- CI runs the promtool unit tests of the recording rules

### Fixed

- Usage rules: a kube-state-metrics restart no longer counts every IDE container restart again; running sessions record 0 for templates without Ready sessions, so weekly quantiles include quiet minutes; the memory and CPU split no longer fails while two kube-state-metrics replicas disagree on the state of an instance

## [0.2.2] - 2026-11-20

### Added

- Usage metrics: label `start_mode` (`eager`, `lazy`, `lazy_fallback`, `none`) on `eduide_session_startup_seconds`, label `template` on `eduide_session_phase_seconds`, finer startup buckets, and the new metrics `eduide_pool_min_idle`, `eduide_pool_max_instances`, `eduide_session_lifetime_seconds` and `eduide_template_resources`, `eduide_template_timeout_seconds`

### Fixed

- The landing page names an environment started with a project template after it ("Web", "Node.js"), so several saved workspaces of one template are told apart in "Your environments"
- Launch traces are complete in Jaeger: the service starts `launch` as the root span and keeps the landing page `traceparent` as a link (it was an unexported parent, so most traces showed as incomplete and were listed by trace id); ADR 0022, OpenAPI 1.1.1

## [0.2.1] - 2026-11-20

### Fixed

- A saved workspace launched without a repository is per starter template: picking "Web" no longer reopens the "Node.js" workspace with its files and ignores the choice

## [0.2.0] - 2026-11-20

The control plane of EduIDE 3.0.0: fixes from the audit of 2026-11-19, listed templates, and the repository is no longer marked experimental.

### Added

- `workspaces.perUser` (default 20) limits the workspaces of one user; beyond it the API answers the new problem code `workspace-limit-reached` (409)
- `IDETemplate.ResolvedTimeouts()`: one place that resolves the session timeouts for operator, service and admin API
- `IDETemplate.spec.listed` (default `true`) and `Template.listed` in the REST API: the landing page shows start tiles only for listed templates. Unlisted templates still launch by name through the API and Artemis links, and their sessions keep display name and logo in "Your environments"

### Changed

- `sessionsPerUser` holds for parallel launches, also across service replicas
- `DELETE /workspaces/{name}` shares the launch budget and runs one at a time per user
- At most 16 event streams per user; a stream ends when its client stops reading for 30 s
- A session whose pod is unschedulable for a reason other than room fails with `start-failed` and no longer puts its node pool under pressure
- The admin API shows the resolved timeouts of a template, not only the fields it sets
- Pool scaler: only the claim results `claimed` and `empty` count as demand; a Prometheus answer without series is unknown demand, not zero; the default `prometheus.timeout` is 10 s
- Chart: Deployments with several replicas spread over nodes; the pool scaler Role no longer grants `patch` on `idepools`
- CI: actions pinned by commit SHA, least-privilege workflow permissions, release gate on tags, image scan before push, nightly vulnerability scans, aggregate job `ci-ok`; a new value in a response enum only warns in `oasdiff`

### Fixed

- A relaunch right after a stop no longer fails on the terminating pod of the stopped session
- A Ready session fails when its pod failed (eviction, node shutdown) instead of staying Ready with a dead URL
- A workspace no longer reports its volume as lost while the claim cache is behind
- A template that sets only `timeouts.idle` still gets its idle warning; a zero `idle` or `max` is the default
- An imported claim that another workspace controls is not shared
- A user at the workspace limit gets an existing workspace back also from a replica whose cache has not seen it yet, instead of `workspace-limit-reached`
- The admin template list survives a template deleted between two reads

### Security

- The agent client of the operator never follows redirects
- The agent bounds headers and connections on all three listeners and strips the configured ID token cookie (`oidc.idTokenCookie`)
- The service bounds request body reads, idle connections and header size; requests without a valid token write at most 20 log lines per minute; without a salt, logs carry no user id
- The landing page moves the deprecated `?artemisToken=` and a `?gitUri=` with credentials out of the URL before the login

### Compatibility

- Additive: the CRD field `IDETemplate.spec.listed` and the API field `Template.listed` (OpenAPI 1.1.0). Upgrade order: CRD chart first, then the control plane chart per deployment.

## [0.1.0] - 2026-11-20

First release of the Go control plane that replaces EduIDE-Cloud (Java). Still marked experimental in this repository.

### Added

- `operator`, `service`, `authz` and `agent` with the CRDs `IDETemplate`, `IDEPool`, `IDEWorkspace` and `IDESession` (`eduide.github.io/v1alpha1`) and the REST API `/api/v1` (OpenAPI 3.1)
- Session auth at Envoy Gateway (SecurityPolicy with OIDC, ext_authz through `authz`), the agent as the only door into the session pod
- Prewarmed pools with claim protocol, capacity pressure per node pool, persistence `none` and `volume`, workspace deletion after last use
- Landing page, pool scaler, the `eduide-session` extension and the charts `eduide-control-plane-crds`, `eduide-control-plane` and `eduide-landing-page`
- Artemis launches: token and repository URL with credentials in the URL fragment (`allowCredentials` for `GIT_URI`)

### Compatibility

- CRD and API version `v1alpha1` / `v1`. Upgrade order: CRD chart first, then the control plane chart per deployment.
