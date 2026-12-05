import Keycloak from 'keycloak-js';

import type { AppConfig } from './config';

/** Signs the user in (redirects when needed). Call after the Artemis token left the URL fragment. */
export async function initKeycloak(config: AppConfig): Promise<Keycloak> {
    const keycloak = new Keycloak(config.keycloak);
    await keycloak.init({
        onLoad: 'login-required',
        pkceMethod: 'S256',
        checkLoginIframe: false,
        // The query stays so a launch link survives the login round trip, the fragment never reaches here.
        redirectUri: window.location.href.split('#')[0]
    });
    return keycloak;
}

/**
 * Where "Sign out" goes. The instance host holds a login cookie of its own that Keycloak's logout does not
 * touch, because Envoy validates and refreshes that token by itself. So the browser goes to the instance host
 * first, which expires its cookies and forwards to the Keycloak logout passed in `return`. Without
 * `instanceHost` in the config this is the plain Keycloak logout and the instance host keeps its login.
 */
export function logoutUrl(keycloak: Pick<Keycloak, 'createLogoutUrl'>, config: AppConfig): string {
    const kc = keycloak.createLogoutUrl() ?? '';
    if (!config.instanceHost) {
        return kc;
    }
    return `https://${config.instanceHost}/oauth2/logout?return=${encodeURIComponent(kc)}`;
}

export function tokenProvider(keycloak: Keycloak): () => Promise<string> {
    return async () => {
        await keycloak.updateToken(30);
        return keycloak.token ?? '';
    };
}
