# 0025. The authz session cookie is not bound to the refresh token

- Status: Accepted
- Date: 2026-12-18
- Refines: [0005](0005-session-auth-at-gateway.md), the binding of `eduide-authz` in its amendment 2026-11-19; the rest of 0005 and [0024](0024-account-switch-and-logout-across-the-two-hosts.md) stay in force
- Contracts: [internal/config/config.go](../../internal/config/config.go) (`OIDC`, `Hosts`), [docs/contracts/metrics.md](../contracts/metrics.md) (`eduide_authz_decisions_total`)

## Context and Problem Statement

authz keeps the owner of a login in its own cookie `eduide-authz`, because the browser drops the ID token cookie when the token expires ([0005](0005-session-auth-at-gateway.md), amendment 2026-11-19).
That amendment bound the cookie to a hash of the refresh token cookie.
The oauth2 filter sets a new refresh token cookie with every refresh, and authz sees it only on the next request.
authz rebound its cookie only on a request with a valid ID token, so only within the token lifetime (Keycloak default 5 minutes) after a refresh.
An IDE that sent no HTTP request in that time came back with a cookie bound to the previous refresh token: authz restarted the login and expired all cookies, and every later fetch and WebSocket reconnect got `401 OAuth flow failed.` until the student reloaded the page.
A quiet IDE talks over its open WebSocket only, so two HTTP requests more than a token lifetime apart, twice in a row, were enough.
Found on the test installation on 2026-12-09: refresh after 5 minutes, signed out after 10.

## Decision Drivers

- An open IDE keeps its login for as long as Keycloak accepts the refresh, whatever the gaps between its requests.
- A cookie that names one account must not count next to the login of another account in the same browser.
- No dependency on a Keycloak realm setting or on the request pattern of the IDE.
- No sign-out of open IDEs at the upgrade.

## Considered Options

1. Keep the binding and make the IDE send a request more often than the token lifetime.
2. Keep the binding and raise the token lifetime of the gateway client in Keycloak.
3. Drop the binding and remove the cookie of another account directly.

## Decision Outcome

Chosen option: "Drop the binding and remove the cookie of another account directly", because it is the only one that holds for every request pattern.

- `eduide-authz` holds the owner and an expiry and is signed as before (HMAC-SHA256, key derived from the user salt, 12 hours).
- authz still accepts cookies in the format up to 3.2.0 and ignores their binding, which the signature covers.
- Without a valid ID token, authz takes the owner from the cookie. The oauth2 filter that follows refreshes the tokens or restarts the login, as before.
- On an allowed request with a valid ID token, authz issues the cookie when it is missing, names another owner or expires within six hours. It does so also without a refresh token cookie; without one the oauth2 filter restarts the login anyway.

The binding kept the cookie of one account from counting next to the login of another. Three rules replace it:

- authz adds a `Set-Cookie` that expires `eduide-authz` to its allow of `/oauth2/callback`, so every new login on the host starts without the cookie. The e2e test `TestGatewayAuth` checks that the header reaches the browser on the redirect the oauth2 filter answers there.
- An allowed request with a valid ID token replaces a cookie of another owner with one of the token's owner.
- A denied request with a valid ID token, and a login restart, expire a cookie that names another owner.

A request without a valid ID token does none of this: there the cookie is the only statement about the owner.

### Consequences

- Good: A refresh no longer needs a second request within the token lifetime. Laptop sleep and quiet IDEs keep their login.
- Good: The cookie still never outlives the Keycloak session of the login cookies in the same browser, because the oauth2 filter must refresh them.
- Bad: The cookie alone names its owner for up to 12 hours. Whoever can read it from the browser profile of a user (it is `HttpOnly`, so script cannot) and has a login of their own reaches that user's running session, also after the user's Keycloak session ended. Before, that also took the refresh token cookie of the same profile and a live Keycloak session. "Sign out" on the landing page expires the cookie when `config.instanceHost` is set ([0024](0024-account-switch-and-logout-across-the-two-hosts.md)).
- Bad: A narrow race stays. An allowed request of one account that renews the cookie can be answered after another account finished its login in the same browser, and puts the first account's cookie back. Any request of the second account with a valid ID token corrects it; it counts only when no such request follows until that ID token expires. Closing it needs a login generation in the cookie that the callback advances, which authz cannot tie to the oauth2 filter's cookies.
- Follow-up: [session-access.md](../architecture/session-access.md) and the comment in `internal/authz/session.go` describe the cookie without the binding.

## Pros and Cons of the Options

### Keep the binding, more frequent requests

- Good, because authz does not change.
- Bad, because a sleeping laptop or a throttled background tab still misses the window, and the IDE stays dead after the next connection drop.

### Keep the binding, longer tokens in Keycloak

- Good, because it needs no deploy and works at once.
- Bad, because it is a setting per realm outside the chart, and an account disabled in Keycloak keeps its IDE access until the token expires.

### Drop the binding

- Good, because the refresh works for every request pattern and the upgrade signs nobody out.
- Bad, because the cookie is worth more on its own (see Consequences).
