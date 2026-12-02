import { Link2, Lock } from 'lucide-react';
import { useCallback, useEffect, useState } from 'react';

import type { Api } from '../api';
import type { Problem } from '../api-client';
import type { GitProvider, GitProviderRepository } from '../apiTypes';
import { formatAgo } from '../format';
import { startConnect } from '../git';
import { useI18n } from '../i18n';
import { httpHref } from '../url';
import { gitErrorText } from './gitError';
import { useNow } from './useNow';

interface GitRepositoryListProps {
    api: Api;
    providers: GitProvider[];
}

const SEARCH_DELAY_MS = 300;
const MAX_ROWS = 100;
const codeOf = (error: unknown): string => (error as Partial<Problem> | undefined)?.code ?? 'internal';

/**
 * The repositories of the connected accounts, newest activity first, with a name search. A row is the start link
 * `/?gitUri=<url>`, so the template picker and the preflight of the start path stay the only way to start.
 * Without a connected account it offers to connect one.
 */
export const GitRepositoryList = ({ api, providers }: GitRepositoryListProps): React.JSX.Element => {
    const { t, lang } = useI18n();
    const now = useNow();
    const [query, setQuery] = useState('');
    // all is the answer without a search. When no provider filled its 100 entries it is the whole list, and a
    // search filters it here instead of asking the service (and its rate limit) on every key.
    const [all, setAll] = useState<{ repos: GitProviderRepository[]; complete: boolean }>();
    const [found, setFound] = useState<GitProviderRepository[]>();
    const [error, setError] = useState<string>();
    const [connectError, setConnectError] = useState<string>();
    // A string key, so a new array with the same providers does not search again.
    const connected = providers
        .filter(p => p.connected)
        .map(p => p.name)
        .join(',');
    const q = query.trim();
    const complete = all?.complete ?? false;

    const fetchRepos = useCallback(
        (search: string): Promise<{ repos: GitProviderRepository[]; complete: boolean; failed?: string }> =>
            Promise.all(
                connected.split(',').map(name =>
                    api.client.GET('/git/providers/{name}/repositories', {
                        params: { path: { name }, query: search ? { q: search } : {} }
                    })
                )
            ).then(results => {
                const merged = results.flatMap(r => r.data ?? []).sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt));
                const list = merged.slice(0, MAX_ROWS);
                const failed = results.find(r => !r.data);
                return {
                    repos: list,
                    // A failed provider makes the list incomplete too, and the merged list must fit the rows.
                    complete: results.every(r => r.data) && merged.length < MAX_ROWS,
                    failed: failed && list.length === 0 ? codeOf(failed.error) : undefined
                };
            }),
        [api, connected]
    );

    useEffect(() => {
        if (!connected) {
            return;
        }
        let stale = false;
        fetchRepos('')
            .then(r => {
                if (!stale) {
                    setAll({ repos: r.repos, complete: r.complete });
                    setError(r.failed);
                }
            })
            .catch(() => !stale && setError('unreachable'));
        return () => {
            stale = true;
        };
    }, [connected, fetchRepos]);

    useEffect(() => {
        if (!connected || !q || complete) {
            setFound(undefined);
            return;
        }
        let stale = false;
        const timer = setTimeout(() => {
            fetchRepos(q)
                .then(r => {
                    if (!stale) {
                        setFound(r.repos);
                        setError(r.failed);
                    }
                })
                .catch(() => !stale && setError('unreachable'));
        }, SEARCH_DELAY_MS);
        return () => {
            stale = true;
            clearTimeout(timer);
        };
    }, [connected, q, complete, fetchRepos]);

    const repos = !q ? all?.repos : complete ? all?.repos.filter(r => r.fullName.toLowerCase().includes(q.toLowerCase())) : found;

    if (!connected) {
        return (
            <section aria-labelledby='git-repos' data-testid='git-repos'>
                <h2 id='git-repos'>
                    {t('git.repos.title')}{' '}
                    <span className='tag' title={t('git.experimental.hint')}>
                        {t('git.experimental')}
                    </span>
                </h2>
                <p className='sub'>{t('git.repos.connect')}</p>
                {connectError && (
                    <div className='alert danger' role='alert'>
                        {connectError}
                    </div>
                )}
                <div className='buttons'>
                    {providers.map(p => (
                        <button
                            key={p.name}
                            className='btn'
                            data-testid='git-connect'
                            onClick={() =>
                                startConnect(api, p.name)
                                    // On success the browser leaves for the Git host, so only a failure gets here.
                                    .then(code => setConnectError(code ? gitErrorText(t, code) : undefined))
                                    .catch(console.error)
                            }
                        >
                            <Link2 aria-hidden />
                            {t('git.connectLabel', { name: p.displayName })}
                        </button>
                    ))}
                </div>
            </section>
        );
    }

    return (
        <section className='repos' aria-labelledby='git-repos' data-testid='git-repos'>
            <h2 id='git-repos'>
                {t('git.repos.title')}{' '}
                <span className='tag' title={t('git.experimental.hint')}>
                    {t('git.experimental')}
                </span>
            </h2>
            <input
                className='repo-search'
                type='search'
                placeholder={t('git.repos.search')}
                aria-label={t('git.repos.search')}
                value={query}
                onChange={e => setQuery(e.target.value)}
            />
            {error && (
                <div className='alert danger' role='alert'>
                    {error === 'git-provider-error' ? t('git.repos.failed') : gitErrorText(t, error)}
                </div>
            )}
            {!repos && !error ? (
                <p role='status' className='sub'>
                    {t('git.repos.loading')}
                </p>
            ) : repos?.length === 0 ? (
                <p className='sub'>{t('git.repos.empty')}</p>
            ) : (
                <ul className='git-rows repo-list'>
                    {repos?.map(r => {
                        const start = httpHref(r.url);
                        return (
                            start && (
                                <li key={r.url}>
                                    <a className='git-row' href={`/?gitUri=${encodeURIComponent(start)}`} data-testid='git-repo'>
                                        <div className='meta'>
                                            <div className='title'>{r.fullName}</div>
                                            <div className='sub'>
                                                {r.private && (
                                                    <>
                                                        <Lock aria-hidden className='inline-icon' />
                                                        {t('git.repos.private')} -{' '}
                                                    </>
                                                )}
                                                {t('git.repos.updated', { time: formatAgo(r.updatedAt, now, lang) })}
                                            </div>
                                        </div>
                                    </a>
                                </li>
                            )
                        );
                    })}
                </ul>
            )}
        </section>
    );
};
