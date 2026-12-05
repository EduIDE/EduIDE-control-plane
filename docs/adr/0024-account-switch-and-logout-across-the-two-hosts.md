# 0024. An account switch re-authenticates on the instance host, and the logout path clears it

- Status: Accepted
- Date: 2026-12-05
- Refines: [0005](0005-session-auth-at-gateway.md), case (c) of its decision table and its `logoutPath`; the rest of 0005 stays in force
- Contracts: [internal/config/config.go](../../internal/config/config.go) (`OIDC`, `Hosts`), [docs/contracts/metrics.md](../contracts/metrics.md) (`eduide_authz_decisions_total`)

## Context and Problem Statement

The landing page and the instance host authenticate separately ([0005](0005-session-auth-at-gateway.md)).
The landing page holds its token in the tab (keycloak.js); the instance host holds a browser-wide cookie with a refresh token that Envoy validates and refreshes on its own, so it never asks Keycloak again.
Switching accounts on the landing page therefore leaves the previous account signed in on the instance host for the whole browser.
Found on the demo installation on 2026-12-03: a user signed in there as one account launched a session as another and got `403 not-owner` for their own session, with `https://instance.<host>/oauth2/logout` as the only way out.
The same gap means a sign-out on the landing page leaves the instance host logged in until its refresh token expires.

## Decision Drivers

- A cookie that names a different owner must never reach another user's session. This is the only thing between two users' workspaces.
- A user who switches accounts must reach their session without knowing a URL.
- No redirect loop, whatever Keycloak's SSO session holds.
- A sign-out must leave no login behind in the browser.
- No dependency on an Envoy Gateway field or a Keycloak realm setting we cannot roll out.

## Considered Options

1. Keep the 403 on the instance host and fix only the sign-out.
2. Redirect a wrong account to the login with `prompt=login` or `prompt=select_account`, so Keycloak offers an account chooser.
3. Redirect a wrong account to the login once, bounded by a marker cookie.

## Decision Outcome

Chosen option: "Redirect once, bounded by a marker cookie", together with authz answering the `logoutPath` itself.

Option 2 is not available: Envoy Gateway's `oidc` has no field for extra authorization parameters (`scopes` and `resources` are all there is), and authz does not build the authorization request - the oauth2 filter does.
Option 1 leaves every browser already in this state on a 403 until the user finds the logout URL.

Case (c) of [0005](0005-session-auth-at-gateway.md) changes: a valid login of an account that does not own the session (a valid ID token, or that account's `eduide-authz` cookie) gets the same redirect as case (b) once.
The auth cookies of the host are expired and the oauth2 filter starts a fresh login.
After a switch on the landing page Keycloak's SSO session already names the new account, so that login is silent and the user lands in the session.

Keycloak can hand back the same account - a session link of another user, or a browser where no switch happened - and a plain redirect would loop.
authz therefore marks the attempt with the cookie `eduide-authz-relogin` (host-only, `Secure`, `HttpOnly`, `SameSite` Lax, 1 minute, stripped by the agent like the other login cookies).
With that cookie in the request, a non-owner is the terminal 403, now with a page that names the cause and links the sign-out of the host.
One minute covers the redirect round trip - a loop runs in well under a second - and is short enough that a later switch gets its own attempt.
Only page navigations are restarted (`Sec-Fetch-Mode` absent or `navigate`): an XHR or WebSocket cannot follow a redirect, and expiring the cookies for one would take the login of an IDE open in another tab with it (the failure of [0005](0005-session-auth-at-gateway.md)'s amendment of 2026-11-19).
The decision itself is unchanged: a different owner never reaches another user's session.
Counted as `login`/`wrong-account` and `deny`/`not-owner` in `eduide_authz_decisions_total`; the `result` values stay `allow`, `deny` and `login`.

authz also answers the `logoutPath` of the SecurityPolicy itself, before the oauth2 filter sees it.
It expires the cookies of the host and redirects to the landing page (`hosts.service`), or to the URL in the query parameter `return` when that URL carries the scheme and host of `oidc.issuerURL`; anything else goes to the landing page, so the path is no open redirect.
The landing page's "Sign out" points at `https://<instanceHost>/oauth2/logout?return=<Keycloak logout URL>`, so one click ends both logins.
`instanceHost` comes from the landing page's `config.json` and is optional: without it the page signs out of Keycloak only, as before.
Envoy's own logout is not used: it ends the Keycloak session too and lands the browser on the instance host root, which serves no page, and its `postLogoutRedirect` field is newer than the Envoy Gateway we run.

### Consequences

- Good: A user who switches accounts reaches their session with no extra step and no knowledge of a URL.
- Good: A sign-out leaves no login behind, so a shared browser does not keep the previous account's sessions reachable.
- Bad: A genuinely foreign session link costs one extra redirect before the 403.
- Bad: authz now owns a path the SecurityPolicy declares. Correctness relies on ext_authz running before oauth2, which [0005](0005-session-auth-at-gateway.md) verified for the filter order of Envoy Gateway. If that order ever changes, Envoy answers the path instead and the browser lands on the instance host root.
- Follow-up: `config.instanceHost` of the `eduide-landing-page` chart has to be set per installation in `EduIDE-deployment`; until then the sign-out half does nothing.
- Follow-up: Once `oidc.postLogoutRedirect` is available in the Envoy Gateway we run, check whether Envoy's own logout plus that field replaces the `return` parameter.

## Pros and Cons of the Options

### Keep the 403, fix only the sign-out

- Good, because authz keeps one answer for every non-owner and nothing new can loop.
- Bad, because a user who switches accounts still gets a 403 for their own session and has to find the logout URL.

### `prompt=login` or `prompt=select_account`

- Good, because the user picks the account and no marker cookie is needed.
- Bad, because Envoy Gateway cannot put the parameter on the authorization request.

### One bounded redirect

- Good, because the common case resolves silently and the foreign case still ends in a 403.
- Bad, because it needs a marker cookie and an extra round trip.
