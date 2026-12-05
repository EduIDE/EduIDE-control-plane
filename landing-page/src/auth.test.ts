import { describe, expect, it } from 'vitest';

import { logoutUrl } from './auth';
import type { AppConfig } from './config';

const config = (instanceHost?: string): AppConfig =>
    ({
        apiBaseUrl: '/api/v1',
        keycloak: { url: 'https://kc.example.org', realm: 'eduide', clientId: 'eduide-landing' },
        instanceHost,
        legal: { imprint: { path: '/legal/imprint.md' }, privacy: { path: '/legal/privacy.md' } }
    }) as AppConfig;

const kc = { createLogoutUrl: () => 'https://kc.example.org/logout?post_logout_redirect_uri=https%3A%2F%2Fide.example.org%2F' };

describe('logoutUrl', () => {
    it('goes through the instance host and carries the Keycloak logout', () => {
        const u = new URL(logoutUrl(kc, config('instance.ide.example.org')));
        expect(u.origin).toBe('https://instance.ide.example.org');
        expect(u.pathname).toBe('/oauth2/logout');
        expect(u.searchParams.get('return')).toBe(kc.createLogoutUrl());
    });

    it('stays with Keycloak when no instance host is configured', () => {
        expect(logoutUrl(kc, config())).toBe(kc.createLogoutUrl());
    });
});
