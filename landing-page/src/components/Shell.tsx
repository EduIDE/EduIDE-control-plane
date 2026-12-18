import type { Api } from '../api';
import type { GitProvider, PublicAnnouncement } from '../apiTypes';
import type { AppConfig } from '../config';
import type { UserInfo } from '../user';
import { Announcements } from './Announcements';
import { Footer } from './Footer';
import { Header } from './Header';

interface ShellProps {
    config: AppConfig;
    user?: UserInfo;
    logoutUrl?: string;
    admin?: boolean;
    /** Announcements the page already has (it loads /status itself). Without it the shell loads them. */
    announcements?: PublicAnnouncement[];
    back?: boolean;
    onMenuOpen?: () => void;
    git?: { api: Api; providers: GitProvider[]; onChange: () => void };
    children: React.ReactNode;
}

/** Header, content and footer of every page. The footer stays at the bottom of the viewport. */
export const Shell = ({
    config,
    user,
    logoutUrl,
    admin,
    announcements,
    back,
    onMenuOpen,
    git,
    children
}: ShellProps): React.JSX.Element => (
    <div className='app'>
        <Header title={config.title} user={user} logoutUrl={logoutUrl} admin={admin} back={back} onMenuOpen={onMenuOpen} git={git} />
        <Announcements baseUrl={config.apiBaseUrl} items={announcements} />
        <main>{children}</main>
        <Footer footerLinks={config.footerLinks} legal={config.legal} />
    </div>
);
