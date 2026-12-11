import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { Api } from '../api';
import type { AdminAnnouncement } from '../apiTypes';
import { I18nProvider } from '../I18nProvider';
import { toLocalInput, validate } from './announcementForm';
import { AdminContext, type AdminContextValue } from './context';
import { adminText } from './messages';
import { AnnouncementsPage } from './pages/Announcements';

const HOUR = 3600_000;
const DAY = 24 * HOUR;
const now = Date.now();
const iso = (ms: number): string => new Date(now + ms).toISOString();
const local = (ms: number): string => {
    const d = new Date(now + ms);
    const p = (n: number): string => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
};

const item = (name: string, over: Partial<AdminAnnouncement> = {}): AdminAnnouncement => ({
    name,
    revision: 2,
    message: `Message of ${name}`,
    startsAt: iso(-HOUR),
    endsAt: iso(2 * DAY),
    ide: false,
    sentTo: 0,
    createdBy: { name: 'alex', at: iso(-3 * DAY) },
    ...over
});

const LIST = [
    item('ann-active', {
        ide: true,
        sentTo: 17,
        eventStartsAt: iso(DAY),
        eventEndsAt: iso(DAY + 2 * HOUR),
        updatedBy: { name: 'sam', at: iso(-2 * HOUR) }
    }),
    item('ann-upcoming', { startsAt: iso(DAY), endsAt: iso(3 * DAY) }),
    item('ann-past', { startsAt: iso(-3 * DAY), endsAt: iso(-DAY) })
];

interface Mock {
    get: ReturnType<typeof vi.fn>;
    post: ReturnType<typeof vi.fn>;
    put: ReturnType<typeof vi.fn>;
    del: ReturnType<typeof vi.fn>;
}

const open = async (list = LIST): Promise<Mock> => {
    const ok = { data: undefined, error: undefined, response: { status: 200 } };
    const mock: Mock = {
        get: vi.fn(async () => ({ data: list, response: { status: 200 } })),
        post: vi.fn(async () => ({ ...ok, data: list[0] })),
        put: vi.fn(async () => ({ ...ok, data: list[0] })),
        del: vi.fn(async () => ok)
    };
    const api = { client: { GET: mock.get, POST: mock.post, PUT: mock.put, DELETE: mock.del } } as unknown as Api;
    const value: AdminContextValue = {
        api,
        lang: 'en',
        ta: (key, params) => adminText('en', key, params),
        now,
        go: () => undefined
    };
    render(
        <I18nProvider initial='en'>
            <AdminContext.Provider value={value}>
                <AnnouncementsPage />
            </AdminContext.Provider>
        </I18nProvider>
    );
    await act(async () => {});
    return mock;
};

const type = (label: string | RegExp, value: string): void => {
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
};
const submit = async (): Promise<void> => {
    await act(async () => {
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    });
};

afterEach(() => vi.restoreAllMocks());

describe('announcement list', () => {
    it('groups active, upcoming and past with windows, IDE flag, revision, sentTo and the last author', async () => {
        await open();
        const groups = screen.getAllByRole('heading', { level: 2 }).map(h => h.textContent);
        expect(groups).toEqual(['Active', 'Upcoming', 'Past']);
        const active = screen.getByText('Message of ann-active').closest('li') as HTMLElement;
        within(active).getByText('Also in IDEs');
        within(active).getByText('Revision 2');
        within(active).getByText('Sent to 17 sessions');
        within(active).getByText(/Event /);
        within(active).getByText(/Last changed by sam, 2 hours ago/);
        const upcoming = screen.getByText('Message of ann-upcoming').closest('li') as HTMLElement;
        within(upcoming).getByText(/Last changed by alex, 3 days ago/);
        expect(within(upcoming).queryByText('Also in IDEs')).toBeNull();
    });

    it('says when there are none', async () => {
        await open([]);
        screen.getByText('No announcements.');
    });
});

describe('create', () => {
    it('sends the converted times and shows the preview and the IDE hint', async () => {
        const mock = await open([]);
        fireEvent.click(screen.getByRole('button', { name: 'New announcement' }));
        type('Message', 'Maintenance <b>tonight</b>\nsecond line');
        expect(screen.getByText('38 / 1024')).toBeTruthy();
        type('Link (optional)', 'https://example.org/m');
        type('Show from', local(HOUR));
        type('Show until', local(2 * DAY));
        type('Event from (optional)', local(DAY));
        type('Event until (optional)', local(DAY + 2 * HOUR));
        expect(screen.queryByText(/Older IDE versions/)).toBeNull();
        fireEvent.click(screen.getByLabelText('Also show in running IDEs'));
        screen.getByText(/Older IDE versions show only the text/);
        // the preview is a single banner, not a landmark of its own
        expect(screen.queryByRole('region')).toBeNull();
        const preview = document.querySelector('.announcement')!;
        expect(preview.textContent).toContain('Maintenance <b>tonight</b>');
        expect(screen.queryByRole('button', { name: 'Dismiss announcement' })).toBeNull();
        expect(screen.queryByLabelText(/Show as new/)).toBeNull();

        await submit();
        expect(mock.post).toHaveBeenCalledTimes(1);
        const body = mock.post.mock.calls[0][1].body;
        expect(mock.post.mock.calls[0][0]).toBe('/admin/announcements');
        expect(body).toEqual({
            message: 'Maintenance <b>tonight</b>\nsecond line',
            link: 'https://example.org/m',
            startsAt: new Date(local(HOUR)).toISOString(),
            endsAt: new Date(local(2 * DAY)).toISOString(),
            eventStartsAt: new Date(local(DAY)).toISOString(),
            eventEndsAt: new Date(local(DAY + 2 * HOUR)).toISOString(),
            ide: true
        });
        // The form closes and the list reloads.
        await waitFor(() => expect(screen.queryByLabelText('Message')).toBeNull());
        expect(mock.get).toHaveBeenCalledTimes(2);
    });

    it('shows the server problem, including the limit', async () => {
        const mock = await open([]);
        fireEvent.click(screen.getByRole('button', { name: 'New announcement' }));
        type('Message', 'Hi');
        type('Show from', local(HOUR));
        type('Show until', local(DAY));
        mock.post.mockResolvedValueOnce({ error: { code: 'announcement-limit-reached', title: 'x', status: 409 }, response: {} });
        await submit();
        expect((await screen.findByRole('alert')).textContent).toContain('maximum number of announcements');
        mock.post.mockResolvedValueOnce({
            error: { code: 'invalid-input', title: 'Invalid', detail: 'endsAt is too late', status: 400 },
            response: {}
        });
        await submit();
        await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('endsAt is too late'));
        screen.getByLabelText('Message');
    });

    it('validates before sending and sends nothing', async () => {
        const mock = await open([]);
        fireEvent.click(screen.getByRole('button', { name: 'New announcement' }));
        await submit();
        const alert = screen.getByRole('alert').textContent!;
        expect(alert).toContain('The message is required.');
        expect(alert).toContain('Show from and show until are required.');
        type('Message', 'Hi');
        type('Link (optional)', 'ftp://example.org');
        type('Show from', local(DAY));
        type('Show until', local(HOUR));
        type('Event from (optional)', local(HOUR));
        await submit();
        const again = screen.getByRole('alert').textContent!;
        expect(again).toContain('http:// or https://');
        expect(again).toContain('Show until must be after show from.');
        expect(again).toContain('Set both event times or none.');
        expect(mock.post).not.toHaveBeenCalled();
    });
});

describe('validate', () => {
    const base = {
        message: 'Hi',
        link: '',
        startsAt: '2026-12-10T10:00',
        endsAt: '2026-12-11T10:00',
        eventStartsAt: '',
        eventEndsAt: '',
        ide: false
    };
    it.each([
        ['valid', {}, []],
        ['too long message', { message: 'x'.repeat(1025) }, ['ann.err.messageLong']],
        ['1024 characters', { message: 'x'.repeat(1024) }, []],
        ['control character', { message: 'a\u0007b' }, ['ann.err.messageControl']],
        ['newline is fine', { message: 'a\nb' }, []],
        ['bidi override', { message: 'a\u202Eb' }, ['ann.err.messageBidi']],
        ['bidi isolate', { message: 'a\u2067b' }, ['ann.err.messageBidi']],
        ['right-to-left mark', { message: 'a\u200Fb' }, ['ann.err.messageBidi']],
        ['markdown link', { message: '[https://a.example](https://b.example)' }, ['ann.err.messageMarkdown']],
        ['whitespace only message', { message: ' \n ' }, ['ann.err.messageEmpty']],
        ['uppercase scheme', { link: 'HTTPS://example.org/x' }, ['ann.err.link']],
        ['whitespace in link', { link: 'https://example.org/a b' }, ['ann.err.link']],
        ['link without host', { link: 'https:///x' }, ['ann.err.link']],
        ['valid link', { link: 'https://example.org/x?a=1' }, []],
        ['link with credentials', { link: 'https://u:p@example.org' }, ['ann.err.link']],
        ['more than 30 days', { endsAt: '2027-01-10T10:00' }, ['ann.err.windowLong']],
        ['exactly 30 days', { endsAt: '2027-01-09T10:00' }, []],
        ['event end before start', { eventStartsAt: '2026-12-10T12:00', eventEndsAt: '2026-12-10T11:00' }, ['ann.err.eventOrder']],
        ['event after the window', { eventStartsAt: '2026-12-12T12:00', eventEndsAt: '2026-12-12T13:00' }, ['ann.err.eventInWindow']],
        ['event inside', { eventStartsAt: '2026-12-10T12:00', eventEndsAt: '2026-12-10T13:00' }, []]
    ])('%s', (_name, over, expected) => {
        expect(validate({ ...base, ...over })).toEqual(expected);
    });

    it('checks the saved seconds that the request keeps', () => {
        const saved = {
            startsAt: '2026-12-10T08:00:00Z',
            endsAt: '2026-12-11T08:00:00Z',
            eventStartsAt: '2026-12-10T09:00:20Z',
            eventEndsAt: '2026-12-10T10:00:00Z'
        };
        const form = {
            ...base,
            startsAt: toLocalInput(saved.startsAt),
            eventStartsAt: toLocalInput(saved.eventStartsAt),
            eventEndsAt: toLocalInput(saved.eventEndsAt)
        };
        // the display end moved onto the minute of the event start, which keeps its 20 seconds
        expect(validate({ ...form, endsAt: toLocalInput(saved.eventStartsAt) }, saved)).toEqual(['ann.err.eventInWindow']);
        expect(validate({ ...form, endsAt: toLocalInput(saved.endsAt) }, saved)).toEqual([]);
    });
});

describe('edit', () => {
    const edit = async (): Promise<Mock> => {
        const mock = await open();
        const li = screen.getByText('Message of ann-active').closest('li') as HTMLElement;
        fireEvent.click(within(li).getByRole('button', { name: 'Edit' }));
        return mock;
    };
    const showAsNew = (): HTMLInputElement => screen.getByLabelText(/Show as new/) as HTMLInputElement;

    it('starts unchecked and keeps it unchecked when the event window is untouched', async () => {
        const mock = await edit();
        expect(showAsNew().checked).toBe(false);
        type('Message', 'Changed text');
        expect(showAsNew().checked).toBe(false);
        await submit();
        expect(mock.put.mock.calls[0][1].params.path.name).toBe('ann-active');
        expect(mock.put.mock.calls[0][1].body.showAsNew).toBe(false);
        expect(mock.put.mock.calls[0][1].body.message).toBe('Changed text');
    });

    it('pre-checks show as new once the event window differs, and the admin can still uncheck it', async () => {
        const mock = await edit();
        type('Event from (optional)', local(DAY + HOUR));
        type('Event until (optional)', local(DAY + 3 * HOUR));
        expect(showAsNew().checked).toBe(true);
        await submit();
        expect(mock.put.mock.calls[0][1].body.showAsNew).toBe(true);
        expect(mock.put.mock.calls[0][1].body.eventStartsAt).toBe(new Date(local(DAY + HOUR)).toISOString());
    });

    it('lets the admin uncheck the pre-check', async () => {
        const mock = await edit();
        type('Event from (optional)', local(DAY + HOUR));
        type('Event until (optional)', local(DAY + 3 * HOUR));
        fireEvent.click(showAsNew());
        expect(showAsNew().checked).toBe(false);
        await submit();
        expect(mock.put.mock.calls[0][1].body.showAsNew).toBe(false);
    });

    it('goes back to unchecked when the event window is restored', async () => {
        await edit();
        const start = (screen.getByLabelText('Event from (optional)') as HTMLInputElement).value;
        type('Event from (optional)', local(DAY + HOUR));
        expect(showAsNew().checked).toBe(true);
        type('Event from (optional)', start);
        expect(showAsNew().checked).toBe(false);
    });
});

describe('edit details', () => {
    it('sends the original timestamps, with seconds, for fields the admin did not change', async () => {
        const stamped = item('ann-s', {
            startsAt: '2026-12-20T10:00:37Z',
            endsAt: '2026-12-22T10:00:41Z',
            eventStartsAt: '2026-12-21T18:00:12Z',
            eventEndsAt: '2026-12-21T20:00:59Z'
        });
        const mock = await open([stamped]);
        fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
        type('Message', 'Only the text changed');
        await submit();
        const body = mock.put.mock.calls[0][1].body;
        expect(body).toMatchObject({
            startsAt: '2026-12-20T10:00:37Z',
            endsAt: '2026-12-22T10:00:41Z',
            eventStartsAt: '2026-12-21T18:00:12Z',
            eventEndsAt: '2026-12-21T20:00:59Z',
            showAsNew: false
        });
    });

    it('a save that finishes late does not close a newer editor', async () => {
        const mock = await open();
        let finish: (v: unknown) => void = () => undefined;
        mock.put.mockImplementation(() => new Promise(resolve => (finish = resolve)));
        const li = screen.getByText('Message of ann-active').closest('li') as HTMLElement;
        fireEvent.click(within(li).getByRole('button', { name: 'Edit' }));
        await submit();
        fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
        fireEvent.click(screen.getByRole('button', { name: 'New announcement' }));
        const gets = mock.get.mock.calls.length;
        await act(async () => finish({ data: LIST[0], error: undefined, response: { status: 200 } }));
        expect((screen.getByLabelText('Message') as HTMLTextAreaElement).value).toBe('');
        await waitFor(() => expect(mock.get.mock.calls.length).toBeGreaterThan(gets));
    });
});

describe('delete', () => {
    it('asks first, cancel keeps it, confirm deletes and reloads', async () => {
        const mock = await open();
        const li = screen.getByText('Message of ann-past').closest('li') as HTMLElement;
        fireEvent.click(within(li).getByRole('button', { name: 'Delete' }));
        const dialog = screen.getByRole('dialog', { name: 'Delete this announcement?' });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(mock.del).not.toHaveBeenCalled();

        fireEvent.click(within(li).getByRole('button', { name: 'Delete' }));
        await act(async () => {
            fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete' }));
        });
        expect(mock.del).toHaveBeenCalledWith('/admin/announcements/{name}', { params: { path: { name: 'ann-past' } } });
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(mock.get).toHaveBeenCalledTimes(2);
    });

    it('keeps the dialog and shows an error when the delete fails', async () => {
        const mock = await open();
        mock.del.mockResolvedValueOnce({ error: { code: 'internal', title: 'x', status: 500 }, response: {} });
        const li = screen.getByText('Message of ann-past').closest('li') as HTMLElement;
        fireEvent.click(within(li).getByRole('button', { name: 'Delete' }));
        await act(async () => {
            fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete' }));
        });
        expect(within(screen.getByRole('dialog')).getByRole('alert').textContent).toContain('could not be deleted');
    });
});
