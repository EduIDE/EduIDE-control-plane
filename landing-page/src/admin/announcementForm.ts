import type { PublicAnnouncement } from '../apiTypes';
import type { AdminKey } from './messages';

export interface FormValues {
    message: string;
    link: string;
    /** `datetime-local` values: browser local time without zone. */
    startsAt: string;
    endsAt: string;
    eventStartsAt: string;
    eventEndsAt: string;
    ide: boolean;
}

export const EMPTY_FORM: FormValues = { message: '', link: '', startsAt: '', endsAt: '', eventStartsAt: '', eventEndsAt: '', ide: false };

export const MAX_MESSAGE = 1024;
const MAX_LINK = 2048;
const LINK = /^https?:\/\/[^\s@/]+(\/\S*)?$/;
const MAX_DISPLAY_MS = 30 * 24 * 60 * 60 * 1000;

const pad = (n: number): string => String(n).padStart(2, '0');

/** ISO time to the value of a `datetime-local` input, in browser local time. */
export function toLocalInput(iso: string | undefined): string {
    if (!iso) {
        return '';
    }
    const d = new Date(iso);
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** The value of a `datetime-local` input (local time) to ISO, or undefined when empty or invalid. */
export function fromLocalInput(value: string): string | undefined {
    const ms = value ? new Date(value).getTime() : Number.NaN;
    return Number.isNaN(ms) ? undefined : new Date(ms).toISOString();
}

const minute = (iso: string | undefined): number | undefined => (iso ? Math.floor(Date.parse(iso) / 60_000) : undefined);

/** Whether the event window of the form differs from the saved one. Seconds are ignored, the inputs have none. */
export function eventChanged(form: FormValues, saved: Pick<PublicAnnouncement, 'eventStartsAt' | 'eventEndsAt'>): boolean {
    return (
        minute(fromLocalInput(form.eventStartsAt)) !== minute(saved.eventStartsAt) ||
        minute(fromLocalInput(form.eventEndsAt)) !== minute(saved.eventEndsAt)
    );
}

/** Mirrors the service rules, so most mistakes show before the request. The service stays the authority. */
export function validate(form: FormValues): AdminKey[] {
    const errors: AdminKey[] = [];
    const length = [...form.message].length;
    if (form.message.trim() === '') {
        errors.push('ann.err.messageEmpty');
    } else if (length > MAX_MESSAGE) {
        errors.push('ann.err.messageLong');
    }
    // Newlines are allowed, every other control character is not.
    // eslint-disable-next-line no-control-regex
    if (/[\u0000-\u0009\u000B-\u001F\u007F]/.test(form.message)) {
        errors.push('ann.err.messageControl');
    }
    if (/[\u202A-\u202E\u2066-\u2069]/.test(form.message)) {
        errors.push('ann.err.messageBidi');
    }
    // Same rule as the CRD pattern and the service: lowercase http or https, a host, no credentials, no whitespace.
    const link = form.link.trim();
    if (link !== '' && (link.length > MAX_LINK || !LINK.test(link))) {
        errors.push('ann.err.link');
    }
    const starts = fromLocalInput(form.startsAt);
    const ends = fromLocalInput(form.endsAt);
    if (!starts || !ends) {
        errors.push('ann.err.windowRequired');
    } else if (Date.parse(ends) <= Date.parse(starts)) {
        errors.push('ann.err.windowOrder');
    } else if (Date.parse(ends) - Date.parse(starts) > MAX_DISPLAY_MS) {
        errors.push('ann.err.windowLong');
    }
    const evStart = fromLocalInput(form.eventStartsAt);
    const evEnd = fromLocalInput(form.eventEndsAt);
    if ((form.eventStartsAt || form.eventEndsAt) && (!evStart || !evEnd)) {
        errors.push('ann.err.eventBoth');
    } else if (evStart && evEnd) {
        if (Date.parse(evEnd) <= Date.parse(evStart)) {
            errors.push('ann.err.eventOrder');
        } else if (ends && Date.parse(evStart) > Date.parse(ends)) {
            errors.push('ann.err.eventInWindow');
        }
    }
    return errors;
}

/** The request body. Optional parts are left out when empty. */
export function toBody(form: FormValues): {
    message: string;
    link?: string;
    startsAt: string;
    endsAt: string;
    eventStartsAt?: string;
    eventEndsAt?: string;
    ide: boolean;
} {
    return {
        message: form.message,
        link: form.link.trim() || undefined,
        startsAt: fromLocalInput(form.startsAt)!,
        endsAt: fromLocalInput(form.endsAt)!,
        eventStartsAt: fromLocalInput(form.eventStartsAt),
        eventEndsAt: fromLocalInput(form.eventEndsAt),
        ide: form.ide
    };
}
