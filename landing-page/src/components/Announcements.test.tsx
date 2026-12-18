import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { PublicAnnouncement } from '../apiTypes';
import { I18nProvider } from '../I18nProvider';
import { Announcements } from './Announcements';

const HOUR = 3600_000;
const iso = (ms: number): string => new Date(Date.now() + ms).toISOString();
const ann = (id: string, over: Partial<PublicAnnouncement> = {}): PublicAnnouncement => ({
    id,
    message: `Message ${id}`,
    startsAt: iso(-HOUR),
    endsAt: iso(30 * HOUR),
    ...over
});

const answer = (announcements?: PublicAnnouncement[]): ReturnType<typeof vi.fn> => {
    const fetchMock = vi.fn(async () => new Response(JSON.stringify({ overall: 'ok', announcements })));
    vi.stubGlobal('fetch', fetchMock);
    return fetchMock;
};

const show = async (lang: 'en' | 'de' = 'en'): Promise<ReturnType<typeof render>> => {
    const view = render(
        <I18nProvider initial={lang}>
            <Announcements baseUrl='/api/v1' />
        </I18nProvider>
    );
    await act(async () => {});
    return view;
};

beforeEach(() => localStorage.clear());
afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

describe('Announcements', () => {
    it('asks the public status without a token and shows only what it returns, in order', async () => {
        const fetchMock = answer([ann('a.1'), ann('b.1')]);
        await show();
        expect(fetchMock).toHaveBeenCalledWith('/api/v1/status');
        const region = screen.getByRole('region', { name: 'Announcements' });
        const texts = Array.from(region.querySelectorAll('.announcement')).map(r => r.textContent);
        expect(texts).toEqual([expect.stringContaining('Message a.1'), expect.stringContaining('Message b.1')]);
    });

    it('shows nothing without announcements', async () => {
        answer(undefined);
        await show();
        expect(screen.queryByRole('region')).toBeNull();
    });

    it('shows nothing when the status cannot be loaded', async () => {
        vi.stubGlobal(
            'fetch',
            vi.fn(async () => new Response('', { status: 500 }))
        );
        await show();
        expect(screen.queryByRole('region')).toBeNull();
        vi.stubGlobal(
            'fetch',
            vi.fn(async () => Promise.reject(new Error('offline')))
        );
        await show();
        expect(screen.queryByRole('region')).toBeNull();
    });

    it('renders the message as text and keeps line breaks', async () => {
        answer([ann('a.1', { message: '<b>x</b>\nsecond line' })]);
        const { container } = await show();
        expect(container.querySelector('.announcement-text b')).toBeNull();
        const text = container.querySelector('.announcement-text') as HTMLElement;
        expect(text.textContent).toBe('<b>x</b>\nsecond line');
    });

    it('opens a link in a new tab with safe rel, and ignores a non-http link', async () => {
        answer([ann('a.1', { link: 'https://example.org/news' }), ann('b.1', { link: 'javascript:alert(1)' })]);
        await show();
        const more = screen.getByRole('link', { name: 'More' });
        expect(more.getAttribute('href')).toBe('https://example.org/news');
        expect(more.getAttribute('target')).toBe('_blank');
        expect(more.getAttribute('rel')).toBe('noopener noreferrer');
        expect(screen.getAllByRole('link')).toHaveLength(1);
    });

    it('is in German with the German dismiss label', async () => {
        answer([ann('a.1', { link: 'https://example.org' })]);
        await show('de');
        screen.getByRole('region', { name: 'Ankündigungen' });
        screen.getByRole('button', { name: 'Ankündigung ausblenden' });
        screen.getByRole('link', { name: 'Mehr' });
    });

    it('shows the event window and the phase label', async () => {
        answer([
            ann('early', { eventStartsAt: iso(48 * HOUR), eventEndsAt: iso(50 * HOUR) }),
            ann('live', { eventStartsAt: iso(-HOUR), eventEndsAt: iso(HOUR) }),
            ann('after', { eventStartsAt: iso(-3 * HOUR), eventEndsAt: iso(-2 * HOUR) })
        ]);
        const { container } = await show();
        expect(screen.getByText('In progress')).toBeTruthy();
        expect(screen.getByText('Ended')).toBeTruthy();
        expect(container.querySelectorAll('.announcement-event')).toHaveLength(3);
        expect(container.querySelectorAll('.announcement.hot')).toHaveLength(1);
    });

    it.each([
        [10, 'Today'],
        [23, 'Soon']
    ])('says the right word in the 24 hours before the event (now %i:00)', async (hour, word) => {
        vi.useFakeTimers({ now: new Date(2026, 11, 12, hour, 0), toFake: ['Date', 'setInterval', 'clearInterval'] });
        answer([ann('a.1', { eventStartsAt: iso(2 * HOUR), eventEndsAt: iso(3 * HOUR) })]);
        await show();
        screen.getByText(word);
    });

    it('stays dismissed after a reload', async () => {
        answer([ann('a.1'), ann('b.1')]);
        const first = await show();
        fireEvent.click(screen.getAllByRole('button', { name: 'Dismiss announcement' })[0]);
        expect(screen.getAllByRole('region')).toHaveLength(1);
        first.unmount();
        await show();
        const regions = screen.getAllByRole('region');
        expect(regions).toHaveLength(1);
        expect(regions[0].querySelectorAll('.announcement')).toHaveLength(1);
        expect(regions[0].textContent).toContain('Message b.1');
    });

    it('comes back in the hot phase and is dismissed separately there', async () => {
        vi.useFakeTimers();
        const a = ann('a.1', { eventStartsAt: iso(25 * HOUR), eventEndsAt: iso(27 * HOUR) });
        answer([a]);
        await show();
        fireEvent.click(screen.getByRole('button', { name: 'Dismiss announcement' }));
        expect(screen.queryByRole('region')).toBeNull();
        await act(async () => {
            await vi.advanceTimersByTimeAsync(2 * HOUR);
        });
        screen.getByRole('region');
        fireEvent.click(screen.getByRole('button', { name: 'Dismiss announcement' }));
        expect(screen.queryByRole('region')).toBeNull();
        expect(JSON.parse(localStorage.getItem('eduide.dismissedAnnouncements')!)).toEqual(['a.1|calm', 'a.1|hot']);
    });

    it('shows a new revision again', async () => {
        answer([ann('a.1')]);
        const first = await show();
        fireEvent.click(screen.getByRole('button', { name: 'Dismiss announcement' }));
        first.unmount();
        answer([ann('a.2')]);
        await show();
        screen.getByRole('region');
    });

    it('polls every 60 seconds and keeps showing the last answer when a poll fails', async () => {
        vi.useFakeTimers();
        const fetchMock = answer([ann('a.1')]);
        await show();
        expect(fetchMock).toHaveBeenCalledTimes(1);
        fetchMock.mockImplementation(async () => new Response('', { status: 503 }));
        await act(async () => {
            await vi.advanceTimersByTimeAsync(60_000);
        });
        expect(fetchMock).toHaveBeenCalledTimes(2);
        screen.getByRole('region');
        fetchMock.mockImplementation(async () => new Response(JSON.stringify({ overall: 'ok' })));
        await act(async () => {
            await vi.advanceTimersByTimeAsync(60_000);
        });
        expect(screen.queryByRole('region')).toBeNull();
    });

    it('drops a retained announcement when its window ends during failing polls', async () => {
        vi.useFakeTimers();
        const fetchMock = answer([ann('a.1', { endsAt: iso(90_000) })]);
        await show();
        screen.getByRole('region');
        fetchMock.mockImplementation(async () => new Response('', { status: 503 }));
        await act(async () => {
            await vi.advanceTimersByTimeAsync(120_000);
        });
        expect(screen.queryByRole('region')).toBeNull();
    });

    it('does not show an announcement that has not started or has ended', async () => {
        answer([ann('future', { startsAt: iso(HOUR), endsAt: iso(2 * HOUR) }), ann('past', { startsAt: iso(-2 * HOUR), endsAt: iso(-HOUR) })]);
        await show();
        expect(screen.queryByRole('region')).toBeNull();
    });
});
