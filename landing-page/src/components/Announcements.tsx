import { Megaphone, X } from 'lucide-react';
import { useState } from 'react';

import { announcementPhase, dismissKey, formatEventWindow, loadDismissed, type Phase, saveDismissed, soonIsToday } from '../announcements';
import type { PublicAnnouncement, PublicStatus } from '../apiTypes';
import { useI18n } from '../i18n';
import { httpHref } from '../url';
import { useNow } from './useNow';
import { usePolling } from './usePolling';

interface BannerProps {
    announcement: PublicAnnouncement;
    now: number;
    onDismiss?: () => void;
}

/** One announcement. The message is rendered as text, never as HTML. Also used for the preview in the admin panel. */
export const AnnouncementBanner = ({ announcement: a, now, onDismiss }: BannerProps): React.JSX.Element => {
    const { t, lang } = useI18n();
    const phase: Phase = announcementPhase(a, now);
    const hot = phase === 'soon' || phase === 'live';
    const label =
        phase === 'soon'
            ? t(soonIsToday(a.eventStartsAt!, now) ? 'announcement.today' : 'announcement.soon')
            : phase === 'live'
              ? t('announcement.live')
              : phase === 'after'
                ? t('announcement.after')
                : undefined;
    const href = httpHref(a.link);
    return (
        <div className={`announcement${hot ? ' hot' : ''}`}>
            <Megaphone aria-hidden />
            <div className='announcement-body'>
                {label && <b className='announcement-phase'>{label}</b>}
                <p className='announcement-text'>{a.message}</p>
                {a.eventStartsAt && a.eventEndsAt && (
                    <p className='announcement-event'>{formatEventWindow(a.eventStartsAt, a.eventEndsAt, lang)}</p>
                )}
                {href && (
                    <a href={href} target='_blank' rel='noopener noreferrer'>
                        {t('announcement.more')}
                    </a>
                )}
            </div>
            {onDismiss && (
                <button className='btn icon' type='button' aria-label={t('announcement.dismiss')} onClick={onDismiss}>
                    <X aria-hidden />
                </button>
            )}
        </div>
    );
};

/** The public status is cached for 15 s by the service. A failed first load shows nothing and never blocks the page; later failures keep the last list. */
async function loadAnnouncements(baseUrl: string): Promise<PublicAnnouncement[]> {
    const res = await fetch(`${baseUrl}/status`);
    if (!res.ok) {
        throw new Error(`status: HTTP ${res.status}`);
    }
    return ((await res.json()) as PublicStatus).announcements ?? [];
}

/** The active announcements on every page, in the order the service gives them. */
export const Announcements = ({ baseUrl, items }: { baseUrl: string; items?: PublicAnnouncement[] }): React.JSX.Element | undefined => {
    // A page that loads /status itself (the status page) hands the list over, so it is not fetched twice.
    const polled = usePolling(() => loadAnnouncements(baseUrl), 60_000, [baseUrl], items === undefined).data;
    const data = items ?? polled;
    const { t } = useI18n();
    const now = useNow();
    const [dismissed, setDismissed] = useState(loadDismissed);
    // The service filters by window too, but a retained answer (failed poll) must not show an expired banner.
    const shown = (data ?? [])
        .filter(a => Date.parse(a.startsAt) <= now && now < Date.parse(a.endsAt))
        .filter(a => !dismissed.includes(dismissKey(a.id, announcementPhase(a, now))));
    if (shown.length === 0) {
        return undefined;
    }
    return (
        // One landmark for the whole stack; the single banners are not landmarks of their own.
        <div className='announcements' role='region' aria-label={t('announcement.label')}>
            {shown.map(a => (
                <AnnouncementBanner
                    key={a.id}
                    announcement={a}
                    now={now}
                    onDismiss={() => setDismissed(list => saveDismissed(list, dismissKey(a.id, announcementPhase(a, now))))}
                />
            ))}
        </div>
    );
};
