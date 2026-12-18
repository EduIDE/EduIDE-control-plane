# 0005. Session auth at the gateway: SecurityPolicy (OIDC) per deployment and ext_authz, no oauth2-proxy

- Status: Accepted
- Date: 2026-11-18
- Decisions: G2, G3, G4, G5, U10
- Contracts: [internal/config/config.go](../../internal/config/config.go) (`OIDC`, `Hosts`), [api/v1alpha1/labels.go](../../api/v1alpha1/labels.go), [docs/contracts/metrics.md](../contracts/metrics.md) (`eduide_authz_*`)

## Context and Problem Statement

Today every session pod carries an oauth2-proxy and a ConfigMap with the allowed e-mail address.
That costs a container and a ConfigMap per session, and the file in the pod changes only when the kubelet syncs the volume, up to about a minute after a claim.
We want authentication and the decision "may this user open this session" at the gateway, with no change to the gateway at claim time.

## Decision Drivers

- Nothing reaches an IDE without a valid login and a matching owner.
- Fail closed, also when authz is down.
- No change to the shared EnvoyProxy of the cluster.
- Warm start below 2 s: no per-claim gateway or file propagation.

## Considered Options

1. oauth2-proxy per pod with an e-mail file written by the agent (fallback).
2. SecurityPolicy with OIDC, plus an ext_authz service that trusts Envoy-set headers.
3. SecurityPolicy with OIDC, plus an ext_authz service that verifies the ID token cookie itself.

## Decision Outcome

Chosen option: "SecurityPolicy with OIDC plus ext_authz that verifies the ID token cookie itself".
Option 1 stays the fallback if the phase 0 spike fails.

### Finding of 2026-11-18

Verified in the Envoy Gateway v1.8.3 source (`internal/xds/translator/httpfilters.go`): the HTTP filter order puts ext_authz (position 5) before oauth2 (8) and jwt_authn (9).
The shared EnvoyProxy of the stud cluster (`mergeGateways`) sets no `filterOrder`, and we may not change it.
Consequence: when ext_authz runs, the OIDC filter has not yet validated or set anything, so authz cannot trust headers derived from the token.

### Design

One SecurityPolicy per deployment selects the session HTTPRoutes by the label `eduide.github.io/route=session` and configures:

- `oidc` (the oauth2 filter) against the deployment's Keycloak realm with the gateway client (`oidc.gatewayClientID`), `cookieNames.idToken: eduide-id` (`oidc.idTokenCookie`), `cookieDomain` covering the instance host and the webview host (G3), and `refreshToken`.
- `extAuth` over gRPC to the `authz` Deployment ([0002](0002-go-single-module-four-binaries.md), G5) with `failOpen: false`.

Because ext_authz runs first, `authz` verifies the ID token cookie itself with go-oidc.
The JWKS is cached and refetched at most once per 30 s per replica, so tokens with forged key ids cannot flood Keycloak; a rotated key is accepted within 30 s.
Issuer comes from `oidc.issuerURL`, audience is the gateway client.
The first path segment must be the same before and after unescaping and dot removal, because Envoy routes on the literal path.
The decision, per request:

| Cookies and token | Answer |
|---|---|
| (a) No auth cookie at all: no `eduide-id`, no `AccessToken*`, `OauthHMAC*`, `OauthExpires*`, `IdToken*` or `RefreshToken*` (Envoy Gateway names them `<Name>-<suffix>`) | allow; the following oauth2 filter forces the login, so nothing reaches the IDE without a valid login |
| (b) ID token present but invalid or expired | 302 to the same URL and expire the auth cookies, so oauth2 starts a fresh login, silent through Keycloak SSO |
| (c) Valid token | allow only if the first path segment is the instance id of a session in phase `Ready` whose `spec.owner` equals the configured user claim (`oidc.userClaim`); otherwise 403 |

- Unknown, free, foreign and released instances get 403 for a logged-in user and the login redirect for an anonymous one.
  An id without a session route does not break this: the chart adds a catch-all HTTPRoute (`PathPrefix /`, label `eduide.github.io/route=session`) on the instance and the webview host. Session routes have longer prefixes and win. Every other path passes the SecurityPolicy and authz first and only then reaches the service, which answers 404.
- The instance id is random and unguessable (label `eduide.github.io/instance`, `status.instance` of the IDESession), so answer (a) leaks nothing about sessions.
- `authz` reads sessions from an own informer only, with no API call per request. WebSockets are checked at the upgrade.
- Results are counted in `eduide_authz_decisions_total` as `allow`, `deny` or `login`.
- On release, the session leaves `Ready` and authz denies at once ([0009](0009-claim-protocol.md)).
- The NetworkPolicy and the agent token stay as the second line ([0019](0019-network-isolation.md), [0006](0006-agent-sidecar.md)).
- On the test cluster, the gateway client is a confidential Keycloak client of its own (separate from the public landing page client), its secret is copied by pipe into the namespace, and the callback is on the instance host (U10).

### Consequences

- Good: No sidecar proxy and no per-session ConfigMap. Claim and release change no gateway state.
- Good: authz does not depend on filter order for correctness: a request without a valid token never passes (c), and one without any cookie is stopped by oauth2.
- Bad: authz parses and verifies a JWT per request (cached keys, cheap). Expired tokens cost one extra redirect.
- Bad: Correctness relies on oauth2 running after ext_authz for case (a). The e2e suite tests a request without cookies against a session route and expects a redirect, never IDE content.
- Follow-up: If a cluster allows an own EnvoyProxy with `filterOrder`, authz can trust Envoy-set headers and drop the token check.
- Follow-up: Observe GEP-1494 (external auth in the Gateway API standard). ext_authz is the standard protocol, so authz stays portable.
- Follow-up: The phase 0 spike measures cookie size, refresh, logout, WebSockets and latency per request.

## Pros and Cons of the Options

### oauth2-proxy per pod

- Good, because it is proven.
- Bad, because of a container and ConfigMap per session and slow file propagation.

### Trust Envoy-set headers

- Good, because authz stays tiny.
- Bad, because it does not work with the given filter order.

### authz verifies the cookie

- Good, because it works without changing the shared EnvoyProxy.
- Bad, because it duplicates token verification that oauth2 also does.
## Amendment 2026-11-18: token cookies in plain text

Envoy Gateway encrypts the access and ID token cookies by default with a key only Envoy knows.
authz then sees no JWT and every request ends in a fresh login (found in the kind e2e run).
The SecurityPolicy therefore sets `oidc.disableTokenEncryption: true`.
The cookies stay `Secure` and `HttpOnly` and are scoped to the instance host.
The agent strips all gateway login cookies (`eduide-id`, `eduide-authz`, `IdToken*`, `AccessToken*`, `RefreshToken*`, `OauthHMAC*`, `OauthExpires*`, `OauthNonce*`, `CodeVerifier*`) before a request reaches the IDE, so code in the IDE never sees the tokens.

## Amendment 2026-11-19: no login redirect for XHR and WebSocket requests

Every login redirect of the oauth2 filter sets two new flow cookies (`OauthNonce-*.<flow>`, `CodeVerifier.<flow>`, Max-Age 600).
XHR, fetch and WebSocket requests cannot follow the redirect to Keycloak (CORS), so an IDE that retried every second collected about 100 cookies within a minute; Envoy then rejected every request of that browser to the instance host with `http2.too_many_headers` for up to 10 minutes (found on test3).
The SecurityPolicy therefore sets `oidc.denyRedirect` for requests with `Sec-Fetch-Mode` `cors`, `no-cors`, `same-origin` or `websocket`: they get a 401 and no flow cookies.
Page navigations (`navigate`) still log in through the redirect.

Envoy also sets the Max-Age of the ID token cookie to the token lifetime, so the browser drops the cookie when the token expires (Keycloak default 5 minutes).
Because ext_authz runs before oauth2, the refresh with `refreshToken: true` never happened: authz saw no ID token and restarted the login.
An open IDE then got a 401 for every new HTTP request and WebSocket reconnect, including lazily loaded parts such as the editor worker, until the student reloaded the page (found on test3).
Accepting an expired ID token does not help, because the cookie is gone; `disableTokenEncryption` leaves the refresh token encrypted, so authz cannot read it either.

authz therefore sets its own cookie `eduide-authz` (HttpOnly, Secure, SameSite Lax, domain `hosts.instance`, 12 hours) on an allowed request with a valid ID token and exactly one refresh token cookie.
It holds the owner and an expiry, is signed with HMAC-SHA256 under a key derived from the user salt (`telemetry.userSaltFile`; without a salt the cookie is off), and is bound to a hash of the refresh token cookie value.
Without a valid ID token, authz takes the owner from this cookie only when the request carries that same refresh token cookie; the ownership check (c) is unchanged.
The oauth2 filter that follows refreshes the tokens and sets new cookies, or restarts the login when Keycloak refuses the refresh, so the cookie never outlives the Keycloak session and is useless without the refresh token it is bound to.
After a refresh the next request carries a valid ID token again and authz rebinds the cookie to the new refresh token.
The agent strips `eduide-authz` like the other login cookies.
Parallel requests without an ID token each refresh with the same refresh token, so Keycloak's "Revoke Refresh Token" must stay off for the gateway client.
Rotating the user salt changes the cookie key and signs everybody out of open IDEs once.

## Amendment 2026-12-18: the authz cookie is no longer bound to the refresh token

The binding of `eduide-authz` to the refresh token cookie (amendment 2026-11-19) broke the refresh it was built for.
The oauth2 filter sets a new refresh token cookie with every refresh, and authz sees it only on the next request.
authz rebound its cookie only on a request with a valid ID token, so only within the token lifetime after a refresh.
An IDE that sent no HTTP request in that time came back with a cookie bound to the previous refresh token: authz restarted the login and expired all cookies, and every later fetch and WebSocket reconnect got `401 OAuth flow failed.` until the student reloaded the page.
A quiet IDE talks over its open WebSocket only, so two HTTP requests more than a token lifetime apart, twice in a row, were enough (found on test3 on 2026-12-09: refresh after 5 minutes, sign-out after 10).

authz therefore drops the binding.
The cookie holds the owner and an expiry and is signed as before.
Cookies in the format up to 3.2.0 stay valid; authz ignores their binding, so the upgrade signs nobody out.
The sentences of the amendment 2026-11-19 about the binding no longer hold; the rest of it does.

The binding kept the cookie of one account from counting next to the login of another account in the same browser.
Two rules replace it:

- authz adds a `Set-Cookie` that expires `eduide-authz` to its allow of `/oauth2/callback`, so every new login on the host starts without the cookie.
  The e2e test `TestGatewayAuth` checks that the header reaches the browser on the redirect the oauth2 filter answers there.
- A request with a valid ID token and a cookie of another owner gets the cookie replaced when authz allows it, and expired when authz denies it or restarts the login.

What stays as before: without an ID token the oauth2 filter after authz must refresh the tokens, so the cookie never outlives the Keycloak session of the login cookies in the same browser.

Accepted cost: the cookie alone now names its owner for up to 12 hours.
Whoever can read it from the browser profile of a user (it is `HttpOnly`, so script cannot) and has a login of their own reaches that user's running session, also after the user's Keycloak session ended.
Before, that also took the refresh token cookie of the same profile and a live Keycloak session.
"Sign out" on the landing page expires the cookie when `config.instanceHost` is set (ADR 0024).
