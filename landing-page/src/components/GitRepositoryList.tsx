import { Link2, Lock } from 'lucide-react';
import { useEffect, useState } from 'react';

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
    const [repos, setRepos] = useState<GitProviderRepository[]>();
    const [error, setError] = useState<string>();
    const [connectError, setConnectError] = useState<string>();
    // A string key, so a new array with the same providers does not search again.
    const connected = providers
        .filter(p => p.connected)
        .map(p => p.name)
        .join(',');

    useEffect(() => {
        if (!connected) {
            return;
        }
        let stale = false;
        const timer = setTimeout(
            () => {
                Promise.all(
                    connected.split(',').map(name =>
                        api.client.GET('/git/providers/{name}/repositories', {
                            params: { path: { name }, query: query.trim() ? { q: query.trim() } : {} }
                        })
                    )
                )
                    .then(results => {
                        if (stale) {
                            return;
                        }
                        const all = results.flatMap(r => r.data ?? []);
                        const failed = results.find(r => !r.data);
                        setRepos(all.sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt)).slice(0, MAX_ROWS));
                        setError(failed && all.length === 0 ? codeOf(failed.error) : undefined);
                    })
                    .catch(() => !stale && setError('unreachable'));
            },
            query ? SEARCH_DELAY_MS : 0
        );
        return () => {
            stale = true;
            clearTimeout(timer);
        };
    }, [api, connected, query]);

    if (!connected) {
        return (
            <section aria-labelledby='git-repos' data-testid='git-repos'>
                <h2 id='git-repos'>{t('git.repos.title')}</h2>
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
        <section aria-labelledby='git-repos' data-testid='git-repos'>
            <h2 id='git-repos'>{t('git.repos.title')}</h2>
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
                    {gitErrorText(t, error)}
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
