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
const LINK = /^https?:\/\/[^\s@/?#]+([/?#]\S*)?$/;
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

type TimeField = 'startsAt' | 'endsAt' | 'eventStartsAt' | 'eventEndsAt';

/** A field the admin did not change keeps its saved ISO timestamp (with seconds); an edited one is converted from the input. */
const timeOf = (form: FormValues, field: TimeField, saved?: Partial<Record<TimeField, string>>): string | undefined => {
    const original = saved?.[field];
    return original && form[field] === toLocalInput(original) ? original : fromLocalInput(form[field]);
};

/** Mirrors the service rules, so most mistakes show before the request. The service stays the authority.
 * It checks the times `toBody` sends, so a saved time keeps its seconds here too. */
export function validate(form: FormValues, saved?: Partial<Record<TimeField, string>>): AdminKey[] {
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
    if (/[\u061C\u200E\u200F\u202A-\u202E\u2066-\u2069]/.test(form.message)) {
        errors.push('ann.err.messageBidi');
    }
    // IDEs render notices as Markdown: a link text could name another site than its target.
    if (form.message.includes('](')) {
        errors.push('ann.err.messageMarkdown');
    }
    // Same rule as the CRD pattern and the service: lowercase http or https, a host, no credentials, no whitespace.
    const link = form.link.trim();
    if (link !== '' && ([...link].length > MAX_LINK || !LINK.test(link))) {
        errors.push('ann.err.link');
    }
    const starts = timeOf(form, 'startsAt', saved);
    const ends = timeOf(form, 'endsAt', saved);
    if (!starts || !ends) {
        errors.push('ann.err.windowRequired');
    } else if (Date.parse(ends) <= Date.parse(starts)) {
        errors.push('ann.err.windowOrder');
    } else if (Date.parse(ends) - Date.parse(starts) > MAX_DISPLAY_MS) {
        errors.push('ann.err.windowLong');
    }
    const evStart = timeOf(form, 'eventStartsAt', saved);
    const evEnd = timeOf(form, 'eventEndsAt', saved);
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

/** The request body. Optional parts are left out when empty. `saved` is the announcement being edited. */
export function toBody(form: FormValues, saved?: Partial<Record<TimeField, string>>): {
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
        startsAt: timeOf(form, 'startsAt', saved)!,
        endsAt: timeOf(form, 'endsAt', saved)!,
        eventStartsAt: timeOf(form, 'eventStartsAt', saved),
        eventEndsAt: timeOf(form, 'eventEndsAt', saved),
        ide: form.ide
    };
}
