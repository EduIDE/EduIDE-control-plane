import { describe, expect, it } from 'vitest';

import html from '../index.html?raw';
import manifestRaw from '../public/manifest.webmanifest?raw';
import faviconSvg from '../public/favicon.svg?raw';

const publicFiles = Object.keys(import.meta.glob('../public/*.png')).map(f => f.replace('../public', ''));
const manifest = JSON.parse(manifestRaw) as {
    name: string;
    short_name: string;
    start_url: string;
    scope: string;
    display: string;
    icons: { src: string; sizes: string; type: string; purpose: string }[];
};

describe('web app manifest', () => {
    it('makes the landing page installable in its own window', () => {
        expect(manifest).toMatchObject({ name: 'EduIDE', short_name: 'EduIDE', start_url: '/', scope: '/', display: 'standalone' });
    });

    it('has existing 192 and 512 icons plus a maskable one', () => {
        for (const size of ['192x192', '512x512']) {
            expect(manifest.icons.some(i => i.sizes === size && i.purpose === 'any')).toBe(true);
        }
        expect(manifest.icons.some(i => i.purpose === 'maskable')).toBe(true);
        for (const icon of manifest.icons) {
            expect(publicFiles.includes(icon.src)).toBe(true);
        }
    });

    it('is linked from index.html with an apple touch icon', () => {
        expect(html).toContain('<link rel="manifest" href="/manifest.webmanifest"');
        expect(html).toContain('<link rel="apple-touch-icon" href="/apple-touch-icon.png"');
        expect(publicFiles.includes('/apple-touch-icon.png')).toBe(true);
    });

    it('links a square favicon, so the browser does not squash the logo', () => {
        expect(html).toContain('<link rel="icon" href="/favicon.ico" sizes="any" />');
        expect(html).toContain('<link rel="icon" href="/favicon.svg" type="image/svg+xml" />');
        const [, , w, h] = faviconSvg.match(/viewBox="([^"]+)"/)![1].split(' ').map(Number);
        expect(w).toBe(h);
    });
});
