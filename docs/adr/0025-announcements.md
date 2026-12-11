# 0025. Announcements on the landing page and in running IDEs

- Status: Accepted
- Date: 2026-12-07
- Decisions: U19 (numbers from [decisions.md](decisions.md)); amends U16 and U17 of [0021](0021-admin-api-and-public-status.md)
- Contracts: [api/v1alpha1/announcement_types.go](../../api/v1alpha1/announcement_types.go), [api/openapi/v1.yaml](../../api/openapi/v1.yaml), [api/agent/v1.yaml](../../api/agent/v1.yaml)

## Context and Problem Statement

Administrators need to tell everyone who opens EduIDE about things such as a maintenance window, and optionally everyone who is working in an IDE around that time.
Until now the only channels were Helm values (a deploy per message) and `kubectl`.
The admin API of [0021](0021-admin-api-and-public-status.md) is read-only and shows users only as hash.
An announcement is the first thing admins write at runtime, and an accountable message needs the name of the admin who wrote it.

## Decision Drivers

- Admins publish and change a message in minutes, without a deploy.
- Visitors see it before they sign in, and running IDEs get it without a reload of the landing page.
- The public `GET /status` stays a measured health summary (U17).
- Additive within `v1` and `v1alpha1`; one release.
- Every write is traceable to an admin.

## Considered Options

1. Helm values (the `config.json` of the landing page and a config key of the service), changed by a deploy.
2. Admin panel at runtime, stored in a ConfigMap.
3. Admin panel at runtime, stored in a new CRD `Announcement`.
4. A severity field (info, warning, critical) on the announcement, against a tone derived from the event window.

## Decision Outcome

Chosen option: "admin panel at runtime, stored in a CRD, with a derived tone".

### U19: announcements

- **D1 Source.** Admins create, edit and delete announcements in the admin panel at runtime. No Helm values, no deploy.
- **D2 Storage.** CRD `Announcement` (`eduide.github.io/v1alpha1`, namespaced). The four existing CRDs stay as they are. The service generates the name (`ann-<random>`) and allows at most 20 objects (409 `announcement-limit-reached`). The service counts, then creates, so concurrent creates pass its check together; the chart therefore adds a `ResourceQuota` (`count/announcements.eduide.github.io: 20`) as the hard limit, and the service answers its refusal with the same 409. The operator deletes an entry 7 days after `endsAt`.
- **D3 Content.** Plain text of 1 to 1024 characters (not blank, newlines allowed, no other control characters, no bidirectional control characters U+061C, U+200E, U+200F, U+202A to U+202E and U+2066 to U+2069, no Markdown link syntax `](`) and an optional link. No severity, no second language, no Markdown. Theia renders notification text as inline Markdown, so `eduide-session` escapes the text, and the service refuses `](` for IDEs with an older extension: a link text must never name another site than its target.
- **D4 Audience.** Every visitor, also before sign-in. The announcements are a new optional field `announcements` of the public `GET /status`.
- **D5 Dismiss.** Visitors can dismiss a banner, per announcement revision and per phase (D9). The landing page keeps the dismissed keys in `localStorage`.
- **D6 Time windows.** The display window `startsAt` and `endsAt` is required, at most 30 days. The optional event window `eventStartsAt` and `eventEndsAt` is the announced thing itself (the maintenance), set together, inside the order `eventStartsAt <= endsAt`. Without an event window the entry is a plain notice.
- **D7 IDE delivery.** The flag `ide` sends the message to sessions as an `info` notice. With an event window: at session start when the session becomes Ready in the 24 h before `eventStartsAt` or during the event (a session that was already Ready when that window opened gets only the soon notice), and to all running sessions 30 min before `eventStartsAt`. Without an event window: at session start during the display window, and to all running sessions when the display window starts. Each trigger runs at most once per session and revision. The notice id is `<name>.<revision>:start` or `<name>.<revision>:soon` (the bookkeeping key; `:soon` when one notice covers both triggers), so the extension shows each trigger and each revision, also with the same message. An IDE with `eduide-session` older than 0.4.0 shows a notice with a repeated message only once per IDE load.
- **D8 During the event.** Information only. No maintenance mode, no blocked starts. `GET /status` stays purely measured (U17 is unchanged): an announced maintenance does not turn `overall` to `down`.
- **D9 Banner tone.** Derived, not stored: neutral until 24 h before `eventStartsAt`, warning from then and during the event; without an event window always neutral. The dismiss key is `<id>|<phase>`, so the banner returns in the warning phase. Several entries stack, ordered by `eventStartsAt`, else `startsAt`.
- **D10 Edits.** The admin decides per edit with `showAsNew`. It raises `spec.revision` by 1; the public `id` is `<name>.<revision>`. A plain edit keeps the revision. The 30 min notice follows the current event time either way.
- **D11 Times in the IDE.** The `Notice` of the agent protocol gets optional `eventStartsAt` and `eventEndsAt`; the extension formats them in the time zone of the extension host and shows its short name (for example "18:00-20:00 UTC"). The extension host runs in the session container, usually in UTC, not in the browser of the viewer, so the name tells the viewer which zone the times are in.
- **D12 Link.** A URL with the lowercase scheme `http` or `https`, a non-empty authority without whitespace, `@`, `/`, `?` and `#` (so no credentials), then optionally a path, query or fragment without whitespace, at most 2048 characters (counted as characters, not bytes). The regular expression is `^https?://[^\s@/?#]+([/?#]\S*)?$`. The CRD pattern, service, agent, extension and landing page form apply the same rule. Protected by the admin role and the audit only; no host allowlist.
- **D13 Audit.** `status.createdBy` and `status.updatedBy` hold the user name (`User.Owner`, claim `oidc.userClaim`) and the time, visible only in the admin API and panel. The service writes one structured log line per write (`action`, `name`, `revision`, `admin`, and for an update the changed spec fields: old and new value for times, `ide` and `link`, only `changed` for the message). The service has no Kubernetes event recorder and does not build one for this, so the log line and the two status fields are the audit trail. The service writes the two status fields with a separate status patch after the create or update. If that patch fails, the admin still gets 201 or 200, the object exists without `createdBy` or `updatedBy`, and the log line still records the admin, so the log line is the authoritative trail.
- **D14 Delivery.** One PR, one release.

### Amendments to 0021

- U16: the admin API is no longer read-only. `POST /admin/announcements`, `PUT` and `DELETE /admin/announcements/{name}` are the first writes. They use the same gate (404 without `oidc.admin`), the same role check (403) and the same rate limit as every admin route.
- U16 also amends the sentence "read-only" in [0010](0010-rest-api-spec-first.md); the accepted text of 0010 stays as written.
- U16: **admins appear by name** in `AdminAnnouncement.createdBy` and `updatedBy`. This is a deliberate exception to "users only as `ownerHash`". It applies to admins acting on announcements only. Every other admin response, and all user data, stays pseudonymous.
- U17: `GET /status` gains `announcements`, absent when none is active: only entries with `startsAt <= now < endsAt`, with exactly `id`, `message`, `link`, `startsAt`, `endsAt`, `eventStartsAt`, `eventEndsAt`. No `ide`, `revision`, `sentTo` or audit field. The 15 s cache and the per-IP rate limit stay; the limit is 1000 requests per minute, because the landing page polls `/status` every 60 s in every open tab, often behind a shared campus NAT address. `TestPublicStatusAllowlist` guards the field list.

### Validation

The service validates every write and answers 400 `invalid-input` naming the field. The CRD repeats the rules as CEL and patterns, so an object created with `kubectl` obeys them as well. `api/v1alpha1/crd_test.go` covers the CEL rules in envtest.

### Rights

The service Role gets `get`, `list`, `watch`, `create`, `update`, `delete` on `announcements` and `patch` on `announcements/status`, in the deployment namespace (the service writes the audit fields with a merge patch, so it never conflicts with the operator). The operator gets `get`, `list`, `watch`, `delete` on `announcements` and `get`, `patch`, `update` on `announcements/status` (generated from the kubebuilder markers; the code uses `patch`).

### Consequences

- Good: an admin publishes a maintenance notice in a minute, and it reaches the landing page, sign-in visitors and running IDEs.
- Good: all changes are additive; without `oidc.admin` nothing new is reachable except the public `announcements` field, which is absent without announcements.
- Good: the tone needs no second field and cannot be set wrongly.
- Bad: the CRD chart must be installed before the control plane chart; the service needs the Announcement CRD to start.
- Bad: admin names are stored in the cluster and shown in the admin panel. Deleting an announcement removes them.
- Bad: a notice already shown in a session cannot be withdrawn after a delete.
- Bad: `status.sentTo` counts only sessions that exist now and got a notice for the current revision; it shrinks when sessions end. The operator keeps the per-session annotation as the source of truth and does not store a running total.
- Bad: the audit is a log line, not a Kubernetes event; log retention bounds how long it is searchable.
- Follow-ups: operator triggers and bookkeeping, agent `Notice` fields, extension, landing page banner and admin page (all in the same release).

## Pros and Cons of the Options

### Helm values

- Good, because it needs no new object or API.
- Bad, because every message is a deploy, which defeats a notice about a maintenance that starts in an hour.

### ConfigMap

- Good, because no CRD change.
- Bad, because it has no schema or CEL validation, no per-entry status and no printable columns; several entries in one key invite conflicting writes.

### CRD

- Good, because each entry is an object with validation, status for audit and delivery counts, and `kubectl get announcements`.
- Bad, because it needs a new CRD in the CRD chart and Role rules for two components.

### Severity field

- Good, because the admin controls the look.
- Bad, because it can contradict the dates (a red banner a week ahead), and "critical" loses its meaning when used for every notice.

### Derived tone

- Good, because the banner turns to warning exactly when the event is near, with no field to maintain.
- Bad, because an admin cannot make an undated notice stand out.
