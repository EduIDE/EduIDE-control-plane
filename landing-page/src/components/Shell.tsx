import type { Api } from '../api';
import type { GitProvider } from '../apiTypes';
import type { AppConfig } from '../config';
import type { UserInfo } from '../user';
import { Footer } from './Footer';
import { Header } from './Header';

interface ShellProps {
    config: AppConfig;
    user?: UserInfo;
    logoutUrl?: string;
    admin?: boolean;
    back?: boolean;
    onMenuOpen?: () => void;
    git?: { api: Api; providers: GitProvider[]; onChange: () => void };
    children: React.ReactNode;
}

/** Header, content and footer of every page. The footer stays at the bottom of the viewport. */
export const Shell = ({ config, user, logoutUrl, admin, back, onMenuOpen, git, children }: ShellProps): React.JSX.Element => (
    <div className='app'>
        <Header title={config.title} user={user} logoutUrl={logoutUrl} admin={admin} back={back} onMenuOpen={onMenuOpen} git={git} />
        <main>{children}</main>
        <Footer footerLinks={config.footerLinks} legal={config.legal} />
    </div>
);
