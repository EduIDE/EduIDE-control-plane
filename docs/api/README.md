# API references

The OpenAPI files are the source. This repository keeps no hand-written copy of them.

| API | Source | Generated from it |
|---|---|---|
| REST API v1 (landing page and clients, base path `/api/v1`) | [api/openapi/v1.yaml](../../api/openapi/v1.yaml) | Server stubs `internal/httpapi/api.gen.go`, TypeScript client `@eduide/control-plane-client` in [clients/typescript](../../clients/typescript) |
| Agent API (operator to agent, extension to agent) | [api/agent/v1.yaml](../../api/agent/v1.yaml) | Types `internal/agentapi/types.gen.go` |
| CRDs (`eduide.github.io/v1alpha1`) | Go types in [api/v1alpha1](../../api/v1alpha1) | YAML in [config/crd](../../config/crd) |

Read the endpoint reference in the OpenAPI file or render it with any OpenAPI viewer.
**Planned:** a rendered HTML reference built from the spec in CI.
The data model behind the endpoints: [data-model.md](../architecture/data-model.md).

A user holds at most 16 event streams at a time (`rate-limited` beyond it), and a stream ends when its client stops reading for 30 s.

REST endpoints (operation ids): `listTemplates`, `watchTemplates` (SSE), `listSessions`, `launchSession`, `getSession`, `deleteSession`, `watchSession` (SSE), `listWorkspaces`, `createWorkspace`, `deleteWorkspace`, `getOverview`, `watchOverview` (SSE).
Since [0020](../adr/0020-landing-page-data-in-the-api.md): `Session.stopsAt` and `stopReason`, `Workspace.deletesAt`, the same on `OverviewItem`, `Template.startEstimate`, `variants`, `includes` and `imageVersion`.
`DELETE /workspaces/{name}` stops a running session on the workspace first and answers 204. The error code `workspace-in-use` is unused and stays in the enum for compatibility.
Health and metrics are on a separate port and are not part of the spec.
Since [0021](../adr/0021-admin-api-and-public-status.md):
- Public, no token (U17): `getPublicStatus` (`GET /status`, cached 15 s, rate limited per IP).
- Admin API, read-only except announcements, tag `admin` (U16, U19): `getAdminStatus`, `watchAdminStatus` (SSE), `listAdminPools`, `listAdminSessions`, `watchAdminSessions` (SSE), `getAdminSession`, `listAdminWorkspaces`, `getAdminProblems`, `listAdminTemplates`, `getAdminConfig`. They need the Keycloak role of `oidc.admin` (403 without it) and answer 404 while the deployment configures no role. Users appear only as `ownerHash`, launch data only as key names.
Since [0025](../adr/0025-announcements.md) the admin API writes announcements: `listAdminAnnouncements`, `createAdminAnnouncement`, `updateAdminAnnouncement` (`showAsNew` raises the revision), `deleteAdminAnnouncement`. Admins appear there by name (`createdBy`, `updatedBy`), the only exception to the hash rule. At most 20 announcements exist (409 `announcement-limit-reached`). `GET /status` lists the active ones in `announcements`. All other admin changes go through Helm values and the CRDs.
Since [0023](../adr/0023-git-accounts-and-git-proxy.md), tag `git`. All endpoints need the bearer token and answer 404 while the deployment configures no provider (except `GET /git/providers`, which is then empty).

| Operation | Request | Answer | Problem codes |
|---|---|---|---|
| `listGitProviders` `GET /git/providers` | none | `[{name, type, host, displayName, connected, login?}]` | |
| `connectGitProvider` `POST /git/providers/{name}/connect` | `{returnTo?}` (relative path) | `{authorizeUrl}` | `not-found`, `invalid-input`, `rate-limited` |
| `gitCallback` `POST /git/callback` | `{state, code}` or `{state, error}` | `{provider, login, returnTo}` | `git-invalid-state`, `git-state-expired`, `git-denied`, `git-provider-error` (502), `rate-limited`, `invalid-input` |
| `disconnectGitProvider` `DELETE /git/providers/{name}` | none | 204 | `not-found`, `rate-limited` |
| `gitPreflight` `POST /git/preflight` | `{gitUri}` | `{result: ok\|connect\|no-access\|not-a-provider\|unknown, provider?{name, displayName}}` | `invalid-input`, `rate-limited` |
| `listGitProviderRepositories` `GET /git/providers/{name}/repositories?q=` | none | `[{fullName, url, private, updatedAt}]`, at most 100, newest activity first | `not-found`, `git-not-connected` (409), `git-provider-error` (502), `rate-limited` |
| `listGitRepositories` `GET /sessions/{name}/git/repositories` | none | `{mode, maxPerSession, sessionRepository?, approved: [{repository, access, approvedAt}]}` | `not-found` |
| `approveGitRepository` `PUT /sessions/{name}/git/repositories` | `{repository, access: read\|write}` | `{repository, access, approvedAt}` | `git-approval-disabled`, `git-access-not-allowed`, `git-approval-limit`, `git-not-a-provider`, `git-not-connected`, `invalid-input`, `not-found`, `rate-limited` |
| `removeGitRepository` `DELETE /sessions/{name}/git/repositories` | `{repository}` | 204 | `invalid-input`, `not-found` |

The public `GET /status` has `gitProviders: [{name, type, host, displayName}]` when providers are configured (absent otherwise).

**Connect flow for the landing page.** The OAuth redirect URI is exactly `https://<hosts.service>/git/callback`, a landing page route (the landing page server answers it with the single-page app; the API lives under `/api/`). The page calls `connectGitProvider`, sends the browser to `authorizeUrl`, and on its return reads `code` and `state` (or `error` and `state`) from the query and posts them to `gitCallback`. No cookie is involved. A state is valid for 10 minutes; several flows can run at once.

**Repository list.** `listGitProviderRepositories` reads the repositories of the user's account with the stored token and returns no token and no provider text. GitLab searches at the host (`/projects?membership=true&search=&search_namespaces=true`), so a query that names the group matches the full path. GitHub has no name search on `/user/repos`, so the service reads the 300 most recently pushed repositories and filters them by name: a match deeper in the list is not found. The call is no use of the account for `inactivityExpiry`. The landing page shows the list on the home page, filters it itself when the unfiltered answer holds fewer than 100 entries, and asks the service only for longer lists; a click opens the start link `/?gitUri=<url>`.

**Approval link.** When a session may not use a repository and approval could help, the Git error message holds `https://<hosts.service>/?session=<session name>&approveRepo=<url-encoded https URL of the repository>&access=<write|read>`. The link says `write` (read and push), or `read` when the deployment's approval mode is `read`. The landing page shows session and repository, requires an explicit click (disabled for a second after the page shows or gets the focus) and calls `approveGitRepository` with its bearer token, then closes its tab. It sends `read` only when the mode of the session's deployment is `read`, otherwise `write`, whatever an old link says. The git-proxy also sends the link in the response header `X-EduIDE-Git-Approve`; the agent turns it into a notice of kind `git-approval` for the IDE (see `docs/operations/git-proxy.md`). The link holds no secret, and the service never approves on a GET. A change (approve, raise, remove) takes effect for new Git requests within 5 seconds.

**Templates for a launch link without a usable template.** `GET /templates` is enough: offer the templates with `listed: true` whose `injectableKeys` contain `GIT_URI`.

## Errors

Errors are RFC 9457 Problem Details with stable codes, for example `capacity-exhausted`, `session-limit-reached` and `workspace-limit-reached` (the user holds `workspaces.perUser` workspaces and must delete one first). A client matches on the code, never on the text.

## Versioning rules

REST ([ADR 0010](../adr/0010-rest-api-spec-first.md)):

- Inside v1 only additive changes: new endpoints, new optional fields, new enum values the client can ignore.
- A breaking change needs `/api/v2` running next to v1, and an ADR.
- Deprecations are announced with the `Deprecation` and `Sunset` headers.
- The spec version is semantic. CI runs `oasdiff` and fails on a breaking change. A new value in a response enum, such as a new error code, only warns (`.github/oasdiff-levels.txt`): clients must tolerate unknown values.
- The TypeScript client has the release version (see [release.md](../development/release.md)).

CRDs ([ADR 0011](../adr/0011-crd-versioning-cel.md)):

- `v1alpha1` now, `v1beta1` from the first productive use, `v1` after a stable semester.
- Changes are additive. Fields are removed only when no deployment in the cluster uses them. CI diffs the CRD schemas (`hack/crddiff`).
- Validation uses CEL rules in the CRD, not an admission webhook.
- Upgrade order: the CRD chart first per cluster, then the control plane chart per deployment ([install.md](../operations/install.md)).

Agent API: same additive rule inside `v1`. The operator and the agent of one release always match, because both ship under one tag.

Change a contract with the skills `add-api-endpoint` and `add-crd-field` in [.claude/skills](../../.claude/skills).
