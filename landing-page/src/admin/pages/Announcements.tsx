import { useRef, useState } from 'react';

import { formatEventWindow } from '../../announcements';
import type { AdminAnnouncement } from '../../apiTypes';
import { AnnouncementBanner } from '../../components/Announcements';
import { Dialog } from '../../components/Dialog';
import { usePolling } from '../../components/usePolling';
import { formatAgo } from '../../format';
import {
    EMPTY_FORM,
    eventChanged,
    type FormValues,
    fromLocalInput,
    MAX_MESSAGE,
    toBody,
    toLocalInput,
    validate
} from '../announcementForm';
import { useAdmin } from '../context';
import type { AdminKey } from '../messages';
import { ok } from '../query';
import { Empty, LoadError, PageHead, Panel, Pill } from '../ui';

type Editing = { name?: string; saved?: AdminAnnouncement; token: number } | undefined;

const formOf = (a: AdminAnnouncement): FormValues => ({
    message: a.message,
    link: a.link ?? '',
    startsAt: toLocalInput(a.startsAt),
    endsAt: toLocalInput(a.endsAt),
    eventStartsAt: toLocalInput(a.eventStartsAt),
    eventEndsAt: toLocalInput(a.eventEndsAt),
    ide: a.ide
});

export const AnnouncementsPage = (): React.JSX.Element => {
    const { api, ta, lang, now } = useAdmin();
    const [version, setVersion] = useState(0);
    const { data, failed } = usePolling(() => ok(api.client.GET('/admin/announcements')), 30_000, [version]);
    const [editing, setEditing] = useState<Editing>();
    // The token of the editor that is open now: a save that finishes late must not close a newer editor.
    const openToken = useRef(0);
    const open = (e: Omit<NonNullable<Editing>, 'token'>): void => {
        openToken.current += 1;
        setEditing({ ...e, token: openToken.current });
    };
    const close = (): void => {
        openToken.current += 1;
        setEditing(undefined);
    };
    const [deleting, setDeleting] = useState<AdminAnnouncement>();
    const [deleteError, setDeleteError] = useState(false);
    const reload = (): void => setVersion(v => v + 1);

    const when = new Intl.DateTimeFormat(lang, { dateStyle: 'medium', timeStyle: 'short', hourCycle: 'h23' });
    const groups: [AdminKey, AdminAnnouncement[]][] = [
        ['ann.active', (data ?? []).filter(a => Date.parse(a.startsAt) <= now && now < Date.parse(a.endsAt))],
        ['ann.upcoming', (data ?? []).filter(a => Date.parse(a.startsAt) > now)],
        ['ann.past', (data ?? []).filter(a => Date.parse(a.endsAt) <= now)]
    ];

    const confirmDelete = async (): Promise<void> => {
        if (!deleting) {
            return;
        }
        setDeleteError(false);
        try {
            const { error } = await api.client.DELETE('/admin/announcements/{name}', { params: { path: { name: deleting.name } } });
            if (error) {
                setDeleteError(true);
                return;
            }
            setDeleting(undefined);
            reload();
        } catch {
            setDeleteError(true);
        }
    };

    return (
        <>
            <PageHead title={ta('nav.announcements')} sub={ta('ann.sub')} />
            {failed && <LoadError />}
            {editing ? (
                <AnnouncementForm
                    key={editing.name ?? 'new'}
                    editing={editing}
                    onDone={() => {
                        if (openToken.current === editing.token) {
                            close();
                        }
                        reload();
                    }}
                    onCancel={close}
                />
            ) : (
                <p>
                    <button className='a-btn' onClick={() => open({})}>
                        {ta('ann.new')}
                    </button>
                </p>
            )}
            {data && data.length === 0 && <Empty>{ta('ann.empty')}</Empty>}
            {groups.map(
                ([title, items]) =>
                    items.length > 0 && (
                        <Panel key={title} title={ta(title)}>
                            <ul className='a-ann-list'>
                                {items.map(a => {
                                    const by = a.updatedBy ?? a.createdBy;
                                    return (
                                        <li key={a.name} className='a-ann'>
                                            <div className='a-ann-main'>
                                                <div className='a-ann-msg'>
                                                    {a.message.length > 140 ? `${a.message.slice(0, 140)}...` : a.message}
                                                </div>
                                                <div className='small'>
                                                    {ta('ann.window', {
                                                        from: when.format(new Date(a.startsAt)),
                                                        until: when.format(new Date(a.endsAt))
                                                    })}
                                                    {a.eventStartsAt &&
                                                        a.eventEndsAt &&
                                                        `, ${ta('ann.event', { window: formatEventWindow(a.eventStartsAt, a.eventEndsAt, lang) })}`}
                                                </div>
                                                <div className='a-chips'>
                                                    {a.ide && <Pill tone='n'>{ta('ann.ide')}</Pill>}
                                                    <span className='a-chip'>{ta('ann.revision', { n: a.revision })}</span>
                                                    {a.ide && <span className='a-chip' title={ta('ann.sentToHint')}>
                                                            {ta('ann.sentTo', { n: a.sentTo })}
                                                        </span>}
                                                </div>
                                                {by && (
                                                    <div className='small'>
                                                        {ta('ann.changedBy', { name: by.name, time: formatAgo(by.at, now, lang) })}
                                                    </div>
                                                )}
                                            </div>
                                            <div className='a-ann-actions'>
                                                <button className='a-btn' onClick={() => open({ name: a.name, saved: a })}>
                                                    {ta('ann.edit')}
                                                </button>
                                                <button
                                                    className='a-btn'
                                                    onClick={() => {
                                                        setDeleteError(false);
                                                        setDeleting(a);
                                                    }}
                                                >
                                                    {ta('ann.delete')}
                                                </button>
                                            </div>
                                        </li>
                                    );
                                })}
                            </ul>
                        </Panel>
                    )
            )}
            {deleting && (
                <Dialog label={ta('ann.deleteTitle')} onClose={() => setDeleting(undefined)}>
                    <h2>{ta('ann.deleteTitle')}</h2>
                    <p className='a-ann-msg'>{deleting.message}</p>
                    <p>{ta('ann.deleteText')}</p>
                    {deleteError && (
                        <div className='a-alert warn' role='alert'>
                            {ta('ann.deleteFailed')}
                        </div>
                    )}
                    <div className='buttons'>
                        <button className='btn' data-autofocus onClick={() => setDeleting(undefined)}>
                            {ta('ann.cancel')}
                        </button>
                        <button className='btn danger' onClick={() => confirmDelete().catch(console.error)}>
                            {ta('ann.delete')}
                        </button>
                    </div>
                </Dialog>
            )}
        </>
    );
};

interface FormProps {
    editing: NonNullable<Editing>;
    onDone: () => void;
    onCancel: () => void;
}

const AnnouncementForm = ({ editing, onDone, onCancel }: FormProps): React.JSX.Element => {
    const { api, ta, now } = useAdmin();
    const { name, saved } = editing;
    const [form, setForm] = useState<FormValues>(saved ? formOf(saved) : EMPTY_FORM);
    // The admin's own choice wins over the automatic one.
    const [asNew, setAsNew] = useState<boolean | undefined>();
    const [errors, setErrors] = useState<string[]>([]);
    const [busy, setBusy] = useState(false);
    const set = <K extends keyof FormValues>(key: K, value: FormValues[K]): void => setForm(f => ({ ...f, [key]: value }));
    const showAsNew = asNew ?? (saved ? eventChanged(form, saved) : false);

    const submit = async (e: React.SyntheticEvent): Promise<void> => {
        e.preventDefault();
        const invalid = validate(form, saved);
        if (invalid.length > 0) {
            setErrors(invalid.map(k => ta(k)));
            return;
        }
        setErrors([]);
        setBusy(true);
        try {
            const body = toBody(form, saved);
            const { error } = name
                ? await api.client.PUT('/admin/announcements/{name}', { params: { path: { name } }, body: { ...body, showAsNew } })
                : await api.client.POST('/admin/announcements', { body });
            if (error) {
                setErrors([
                    error.code === 'announcement-limit-reached' ? ta('ann.limit') : (error.detail ?? error.title ?? ta('ann.saveFailed'))
                ]);
                return;
            }
            onDone();
        } catch {
            setErrors([ta('ann.saveFailed')]);
        } finally {
            setBusy(false);
        }
    };

    const start = fromLocalInput(form.startsAt);
    const end = fromLocalInput(form.endsAt);
    const evStart = fromLocalInput(form.eventStartsAt);
    const evEnd = fromLocalInput(form.eventEndsAt);
    const link = form.link.trim();

    return (
        <Panel title={ta(name ? 'ann.formEdit' : 'ann.formNew')}>
            <form className='a-form' onSubmit={e => submit(e).catch(console.error)} noValidate>
                <label>
                    {ta('ann.message')}
                    <textarea rows={4} value={form.message} onChange={e => set('message', e.target.value)} />
                </label>
                <div className='small'>{ta('ann.counter', { n: [...form.message].length, max: MAX_MESSAGE })}</div>
                <label>
                    {ta('ann.link')}
                    <input type='url' value={form.link} onChange={e => set('link', e.target.value)} />
                </label>
                <div className='a-form-row'>
                    <label>
                        {ta('ann.startsAt')}
                        <input type='datetime-local' value={form.startsAt} onChange={e => set('startsAt', e.target.value)} />
                    </label>
                    <label>
                        {ta('ann.endsAt')}
                        <input type='datetime-local' value={form.endsAt} onChange={e => set('endsAt', e.target.value)} />
                    </label>
                </div>
                <div className='a-form-row'>
                    <label>
                        {ta('ann.eventStartsAt')}
                        <input type='datetime-local' value={form.eventStartsAt} onChange={e => set('eventStartsAt', e.target.value)} />
                    </label>
                    <label>
                        {ta('ann.eventEndsAt')}
                        <input type='datetime-local' value={form.eventEndsAt} onChange={e => set('eventEndsAt', e.target.value)} />
                    </label>
                </div>
                <label className='a-check'>
                    <input type='checkbox' checked={form.ide} onChange={e => set('ide', e.target.checked)} />
                    {ta('ann.ideCheck')}
                </label>
                {form.ide && <p className='a-note'>{ta('ann.ideHint')}</p>}
                {name && (
                    <label className='a-check'>
                        <input type='checkbox' checked={showAsNew} onChange={e => setAsNew(e.target.checked)} />
                        {ta('ann.showAsNew')}
                    </label>
                )}
                {errors.length > 0 && (
                    <div className='a-alert warn' role='alert'>
                        <ul>
                            {errors.map(m => (
                                <li key={m}>{m}</li>
                            ))}
                        </ul>
                    </div>
                )}
                {form.message.trim() !== '' && (
                    <div className='a-ann-preview'>
                        <div className='small'>{ta('ann.preview')}</div>
                        <AnnouncementBanner
                            now={now}
                            announcement={{
                                id: 'preview',
                                message: form.message,
                                link: link || undefined,
                                startsAt: start ?? new Date(now).toISOString(),
                                endsAt: end ?? new Date(now).toISOString(),
                                eventStartsAt: evStart && evEnd ? evStart : undefined,
                                eventEndsAt: evStart && evEnd ? evEnd : undefined
                            }}
                        />
                    </div>
                )}
                <div className='buttons'>
                    <button className='a-btn' type='submit' disabled={busy}>
                        {ta(busy ? 'ann.saving' : 'ann.save')}
                    </button>
                    <button className='a-btn' type='button' onClick={onCancel}>
                        {ta('ann.cancel')}
                    </button>
                </div>
            </form>
        </Panel>
    );
};
