import { beforeEach, describe, expect, it, vi } from 'vitest';

import { announcementPhase, dismissKey, formatEventWindow, loadDismissed, saveDismissed, soonIsToday } from './announcements';

const HOUR = 3600_000;
const at = (ms: number): string => new Date(ms).toISOString();
const NOW = new Date(2026, 11, 12, 12, 0).getTime();

describe('announcementPhase', () => {
    const event = { eventStartsAt: at(NOW + 6 * HOUR), eventEndsAt: at(NOW + 8 * HOUR) };
    it.each([
        ['no event window', {}, NOW, 'none'],
        ['only one event time', { eventStartsAt: at(NOW) }, NOW, 'none'],
        ['more than 24 h before', event, NOW - 19 * HOUR, 'early'],
        ['exactly 24 h before', event, NOW + 6 * HOUR - 24 * HOUR, 'soon'],
        ['just before the start', event, NOW + 6 * HOUR - 1, 'soon'],
        ['at the start', event, NOW + 6 * HOUR, 'live'],
        ['just before the end', event, NOW + 8 * HOUR - 1, 'live'],
        ['at the end', event, NOW + 8 * HOUR, 'after'],
        ['long after', event, NOW + 100 * HOUR, 'after']
    ])('%s -> %s', (_name, a, now, expected) => {
        expect(announcementPhase(a, now)).toBe(expected);
    });
});

describe('dismissKey', () => {
    it('groups none, early and after as calm and soon and live as hot', () => {
        expect(dismissKey('a.1', 'none')).toBe('a.1|calm');
        expect(dismissKey('a.1', 'early')).toBe('a.1|calm');
        expect(dismissKey('a.1', 'after')).toBe('a.1|calm');
        expect(dismissKey('a.1', 'soon')).toBe('a.1|hot');
        expect(dismissKey('a.1', 'live')).toBe('a.1|hot');
    });
});

describe('soonIsToday', () => {
    it('is true on the local date of now only', () => {
        expect(soonIsToday(at(NOW + 6 * HOUR), NOW)).toBe(true);
        expect(soonIsToday(at(NOW + 20 * HOUR), NOW)).toBe(false);
    });
});

describe('formatEventWindow', () => {
    it('shows one date and a time range on the same day, with a plain hyphen', () => {
        const text = formatEventWindow(at(new Date(2026, 11, 12, 18, 0).getTime()), at(new Date(2026, 11, 12, 20, 0).getTime()), 'en');
        expect(text).toMatch(/12/);
        expect(text).toContain('18:00-20:00');
        expect(text).not.toContain(String.fromCharCode(0x2013));
    });
    it('shows both dates when the event ends on another day', () => {
        const text = formatEventWindow(at(new Date(2026, 11, 12, 22, 0).getTime()), at(new Date(2026, 11, 13, 2, 0).getTime()), 'de');
        expect(text).toContain('22:00 - ');
        expect(text).toContain('02:00');
        expect(text).toContain('13');
    });
});

describe('dismissed keys in storage', () => {
    beforeEach(() => {
        localStorage.clear();
        vi.restoreAllMocks();
    });
    it('keeps a key across loads and does not duplicate it', () => {
        saveDismissed(saveDismissed([], 'a|calm'), 'a|calm');
        expect(loadDismissed()).toEqual(['a|calm']);
    });
    it('caps the list at 32 and keeps the newest', () => {
        let list: string[] = [];
        for (let i = 0; i < 40; i++) {
            list = saveDismissed(list, `k${i}|calm`);
        }
        expect(list).toHaveLength(32);
        expect(loadDismissed()).toEqual(list);
        expect(list[0]).toBe('k8|calm');
        expect(list[31]).toBe('k39|calm');
    });
    it.each(['not json', '{"a":1}', '"text"'])('ignores invalid content %s', raw => {
        localStorage.setItem('eduide.dismissedAnnouncements', raw);
        expect(loadDismissed()).toEqual([]);
    });
    it('drops non-string entries', () => {
        localStorage.setItem('eduide.dismissedAnnouncements', JSON.stringify(['a|calm', 5, undefined]));
        expect(loadDismissed()).toEqual(['a|calm']);
    });
    it('survives unavailable storage', () => {
        vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
            throw new Error('blocked');
        });
        vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
            throw new Error('blocked');
        });
        expect(loadDismissed()).toEqual([]);
        expect(saveDismissed([], 'a|calm')).toEqual(['a|calm']);
    });
});
