import type { PublicAnnouncement } from './apiTypes';
import type { Lang } from './i18n';

export type Phase = 'none' | 'early' | 'soon' | 'live' | 'after';

const DAY_MS = 24 * 60 * 60 * 1000;

/** Where an announcement stands relative to its event window (D9). Without an event window it is a plain notice. */
export function announcementPhase(a: Pick<PublicAnnouncement, 'eventStartsAt' | 'eventEndsAt'>, now: number): Phase {
    if (!a.eventStartsAt || !a.eventEndsAt) {
        return 'none';
    }
    const start = Date.parse(a.eventStartsAt);
    const end = Date.parse(a.eventEndsAt);
    if (now >= end) {
        return 'after';
    }
    if (now >= start) {
        return 'live';
    }
    return now >= start - DAY_MS ? 'soon' : 'early';
}

export const isHot = (phase: Phase): boolean => phase === 'soon' || phase === 'live';

/** A dismissed banner stays hidden within its group, but returns when the event gets close (calm to hot). */
export const dismissKey = (id: string, phase: Phase): string => `${id}|${isHot(phase) ? 'hot' : 'calm'}`;

const sameDay = (a: Date, b: Date): boolean => a.toDateString() === b.toDateString();

/** "Today" when the event starts on the local date of `now`, otherwise "Soon". */
export const soonIsToday = (eventStartsAt: string, now: number): boolean => sameDay(new Date(eventStartsAt), new Date(now));

/** The event in browser local time and UI language: "Fri, 12 Dec, 18:00-20:00", or both dates when it spans days. */
export function formatEventWindow(startIso: string, endIso: string, lang: Lang): string {
    const start = new Date(startIso);
    const end = new Date(endIso);
    const date = new Intl.DateTimeFormat(lang, { weekday: 'short', day: 'numeric', month: 'short' });
    const time = new Intl.DateTimeFormat(lang, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
    if (sameDay(start, end)) {
        return `${date.format(start)}, ${time.format(start)}-${time.format(end)}`;
    }
    return `${date.format(start)}, ${time.format(start)} - ${date.format(end)}, ${time.format(end)}`;
}

const STORAGE_KEY = 'eduide.dismissedAnnouncements';
const MAX_DISMISSED = 32;

export function loadDismissed(): string[] {
    try {
        const parsed: unknown = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '[]');
        return Array.isArray(parsed) ? parsed.filter((k): k is string => typeof k === 'string').slice(-MAX_DISMISSED) : [];
    } catch {
        return [];
    }
}

/** Adds a key and keeps the newest 32. Returns the new list even when storage is blocked, so the banner still goes away. */
export function saveDismissed(list: string[], key: string): string[] {
    const next = [...list.filter(k => k !== key), key].slice(-MAX_DISMISSED);
    try {
        localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
    } catch {
        // Blocked storage only means the choice is not remembered.
    }
    return next;
}
