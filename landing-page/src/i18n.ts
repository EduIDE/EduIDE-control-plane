import { createContext, useContext } from 'react';

const en = {
    'brand.logoAlt': 'EduIDE',
    'announcement.label': 'Announcements',
    'announcement.dismiss': 'Dismiss announcement',
    'announcement.more': 'More',
    'announcement.today': 'Today',
    'announcement.soon': 'Soon',
    'announcement.live': 'In progress',
    'announcement.after': 'Ended',
    'greeting.back': 'Welcome back, {name}',
    'greeting.backAnon': 'Welcome back',
    'greeting.new': 'Welcome, {name}',
    'greeting.newAnon': 'Welcome',
    'lead.back': 'Pick up where you left off, or start a new session.',
    'lead.new': 'Pick a template. It opens in your browser, nothing to install.',
    'section.mine': 'Your sessions',
    'section.new': 'Start new',
    'empty.mine': 'Sessions you start show up here, so you can open them again later.',
    'loading.mine': 'Loading your sessions...',
    connectionLost: 'Lost the connection to the service, retrying.',
    templatesFailed: 'Could not load the templates.',
    unknownTemplate: 'Unknown template: {name}',
    account: 'Account {label}',
    language: 'Language',
    signOut: 'Sign out',
    'persistence.saved': 'Saved workspace',
    'persistence.temporary': 'Temporary session',
    'persistence.savedLong': 'Your files are kept after the session stops, so you can continue later.',
    'persistence.temporaryLong': 'Your files are deleted when the session stops.',
    'ready.instantly': 'Ready instantly',
    'ready.about': 'Ready in about {n} s',
    'tile.start': 'Start {name}',
    'tile.includes': 'What {name} includes',
    'info.title': 'What this template includes',
    'info.variants': 'Starter projects',
    'info.whatsIncluded': "What's included",
    'pick.title': 'New {name} session',
    'pick.subtitle': 'Pick a starter project',
    'pick.legend': 'Starter project',
    'pick.empty': 'Empty project',
    'pick.emptyDesc': 'Start with an empty folder',
    start: 'Start',
    cancel: 'Cancel',
    close: 'Close',
    back: 'Back',
    tryAgain: 'Try again',
    delete: 'Delete',
    'row.saved': 'saved workspace',
    'row.temporary': 'temporary session',
    'row.startedAgo': 'started {time}',
    'row.lastUsedAgo': 'last used {time}',
    'life.stopsIdle': 'Stops at {time} if inactive',
    'life.stopsMax': 'Stops at {time} (time limit)',
    'life.filesDeleted': ', files are deleted then',
    'life.deletesOn': 'Deleted on {date}',
    'life.unlessStart': ' unless you start it',
    'delete.title': 'Delete {title}?',
    'delete.text': 'All files of this workspace are deleted permanently and cannot be restored.',
    'delete.running': 'The open IDE stops.',
    'delete.retry': 'Deleting did not work. Try again in a moment.',
    'delete.failed': 'The workspace could not be deleted.',
    'launch.sending': 'Sending request',
    'launch.accepted': 'Request accepted',
    'launch.starting': 'Starting your session',
    'launch.opening': 'Opening the IDE',
    'launch.estimate': 'Usually ready in about {n} seconds.',
    'launch.steps': 'Progress',
    'limit.titleOne': 'You already have 1 session running',
    'limit.title': 'You already have {n} sessions running',
    'limit.text': 'Delete one to start a new one, or continue in one of these.',
    'error.capacity-exhausted': 'The cluster is full right now. Please try again in a few minutes.',
    'error.persistence-not-allowed': 'This template does not support the requested storage mode.',
    'error.template-not-found': 'This template does not exist.',
    'error.start-failed': 'The session could not be started.',
    'error.rate-limited': 'Too many requests. Please wait a moment and try again.',
    'error.workspace-limit-reached':
        'You have reached the maximum number of saved workspaces. Delete one you no longer need and try again.',
    'error.unauthorized': 'Your login expired. Reload the page to sign in again.',
    'error.forbidden': 'You are not allowed to start a session from this template.',
    'error.unreachable': 'The service could not be reached.',
    'error.connection-lost': 'Lost the connection to the service.',
    'error.no-address': 'The session has no valid address.',
    'error.host-not-allowed': 'Repositories from {host} cannot be opened here. Ask your course team for a link to an approved repository.',
    'error.invalid-input': 'The link contains a value this template does not accept.',
    'error.generic': 'Something went wrong.',
    startFailed: 'The page could not be started. Please reload.',
    'footer.version': 'EduIDE {version}',
    'footer.github': 'GitHub',
    'footer.bug': 'Report a bug',
    'footer.imprint': 'Imprint',
    'footer.privacy': 'Privacy',
    'footer.status': 'Status',
    'menu.admin': 'Admin',
    'legal.imprint': 'Imprint',
    'legal.privacy': 'Privacy',
    'legal.loading': 'Loading...',
    'legal.failed': 'This page is not available.',
    'legal.home': 'Back to EduIDE',
    'menu.git': 'Git accounts',
    'git.repos.title': 'Your repositories',
    'git.repos.search': 'Search repositories',
    'git.repos.loading': 'Loading repositories...',
    'git.repos.empty': 'No repositories found.',
    'git.repos.failed': 'The repositories could not be loaded. Try again later.',
    'git.repos.private': 'private',
    'git.repos.updated': 'active {time}',
    'git.repos.connect': 'Connect a Git account to see your repositories here and open them in EduIDE.',
    'git.title': 'Git accounts',
    'git.experimental': 'Experimental',
    'git.experimental.hint': 'This feature is new and may still change.',
    'git.intro':
        'Connect an account to use your private repositories in EduIDE. EduIDE uses it only for the repository a session was started with and for repositories you approve. The token stays on the EduIDE server and never enters the IDE.',
    'git.logged':
        "EduIDE logs pushes and refused Git requests. It keeps the connection until you disconnect, and removes it after the provider's inactivity period.",
    'git.connect': 'Connect',
    'git.connectLabel': 'Connect {name}',
    'git.disconnect': 'Disconnect',
    'git.disconnectLabel': 'Disconnect {name}',
    'git.notConnected': 'Not connected',
    'git.connectedAs': 'Connected as {login}',
    'git.disconnectTitle': 'Disconnect {name}?',
    'git.disconnectText':
        'EduIDE deletes the stored token and revokes it at the provider. Running sessions lose access to your private repositories within seconds.',
    'git.loading': 'Working...',
    'git.callback.working': 'Connecting your account...',
    'git.callback.success': 'Account {login} connected. Taking you back...',
    'git.callback.missing': 'There is nothing to complete. Start the connection again.',
    'git.callback.home': 'Back to EduIDE',
    'git.gate.checking': 'Checking the repository...',
    'git.gate.connectTitle': 'This repository needs your {name} account',
    'git.gate.connectText': 'Connect your account to continue. The repository may also not exist, or the link may be wrong.',
    'git.gate.noAccessTitle': 'No access to this repository',
    'git.gate.noAccessLogin': 'The repository does not exist, or your {name} account {login} has no access to it.',
    'git.gate.noAccess': 'The repository does not exist, or your connected {name} account has no access to it.',
    'git.gate.switch': 'Connect another account',
    'git.gate.switchHint': 'To use a different account, sign out at {name} first, then connect. The new account replaces the old one.',
    'git.pick.title': 'Open {repo}',
    'git.pick.text': 'Choose a template for this repository.',
    'git.pick.unknown': 'The template {name} from the link does not exist.',
    'git.pick.none': 'No template can open a repository.',
    'git.approve.title': 'Allow Git access for a session?',
    'git.approve.session': 'Session',
    'git.approve.repo': 'Repository',
    'git.approve.sessionRepo': 'Started with repository',
    'git.approve.access': 'Requested access',
    'git.approve.read': 'Read (clone and fetch)',
    'git.approve.write': 'Read and write (clone, fetch and push)',
    'git.approve.warn': 'Only allow this if you just ran a Git command in this session yourself.',
    'git.approve.allow': 'Allow',
    'git.approve.decline': 'Decline',
    'git.approve.done': 'Approved. You can go back to the IDE and repeat the Git command.',
    'git.approve.declined': 'Nothing was approved. You can close this page.',
    'git.approve.invalid': 'This link is not valid. Nothing was approved.',
    'git.approve.started': 'started {time}',
    'git.approve.list': 'Approved repositories',
    'git.approve.start': 'Started with this session',
    'git.approve.none': 'No repositories approved.',
    'git.approve.remove': 'Remove',
    'git.approve.removeLabel': 'Remove {repo}',
    'git.error.git-invalid-state':
        'The connection could not be completed: it was started by another account or is not valid. Start it again.',
    'git.error.git-state-expired': 'The connection took too long. Start it again.',
    'git.error.git-denied': 'The provider did not get your permission, so nothing was connected.',
    'git.error.git-provider-error': 'The provider did not accept the connection. Try again later.',
    'git.error.git-approval-disabled': 'This installation does not allow approving more repositories.',
    'git.error.git-access-not-allowed': 'This installation does not allow this kind of access. Pushing needs the session repository.',
    'git.error.git-approval-limit': 'This session has reached the limit of approved repositories. Remove one first.',
    'git.error.git-not-connected': 'You have no account at this repository host. Connect it first.',
    'git.error.git-not-a-provider': 'This host is not a Git provider of this installation.',
    'git.error.not-found': 'Not found: the session does not exist, is not yours, or has ended.',
    'git.error.invalid-input': 'The repository address is not valid.',
    'git.error.rate-limited': 'Too many requests. Please wait a moment and try again.',
    'git.error.unauthorized': 'Your login expired. Reload the page to sign in again.',
    'git.error.unreachable': 'The service could not be reached.',
    'git.error.generic': 'Something went wrong.'
} as const;

export type MessageKey = keyof typeof en;

const de: Record<MessageKey, string> = {
    'brand.logoAlt': 'EduIDE',
    'announcement.label': 'Ankündigungen',
    'announcement.dismiss': 'Ankündigung ausblenden',
    'announcement.more': 'Mehr',
    'announcement.today': 'Heute',
    'announcement.soon': 'Demnächst',
    'announcement.live': 'Läuft gerade',
    'announcement.after': 'Beendet',
    'greeting.back': 'Willkommen zurück, {name}',
    'greeting.backAnon': 'Willkommen zurück',
    'greeting.new': 'Willkommen, {name}',
    'greeting.newAnon': 'Willkommen',
    'lead.back': 'Mach dort weiter, wo du aufgehört hast, oder starte eine neue Session.',
    'lead.new': 'Wähle ein Template. Es öffnet sich im Browser, du musst nichts installieren.',
    'section.mine': 'Deine Sessions',
    'section.new': 'Neue Session starten',
    'empty.mine': 'Sessions, die du startest, erscheinen hier, damit du sie später wieder öffnen kannst.',
    'loading.mine': 'Deine Sessions werden geladen...',
    connectionLost: 'Die Verbindung zum Dienst ist abgebrochen, neuer Versuch läuft.',
    templatesFailed: 'Die Templates konnten nicht geladen werden.',
    unknownTemplate: 'Unbekanntes Template: {name}',
    account: 'Konto {label}',
    language: 'Sprache',
    signOut: 'Abmelden',
    'persistence.saved': 'Gespeicherter Workspace',
    'persistence.temporary': 'Temporäre Session',
    'persistence.savedLong': 'Deine Dateien bleiben erhalten, wenn die Session stoppt, du kannst also später weitermachen.',
    'persistence.temporaryLong': 'Deine Dateien werden gelöscht, wenn die Session stoppt.',
    'ready.instantly': 'Sofort bereit',
    'ready.about': 'Bereit in etwa {n} s',
    'tile.start': '{name} starten',
    'tile.includes': 'Was {name} enthält',
    'info.title': 'Was dieses Template enthält',
    'info.variants': 'Startprojekte',
    'info.whatsIncluded': 'Was ist enthalten',
    'pick.title': 'Neue {name}-Session',
    'pick.subtitle': 'Startprojekt wählen',
    'pick.legend': 'Startprojekt',
    'pick.empty': 'Leeres Projekt',
    'pick.emptyDesc': 'Mit einem leeren Ordner beginnen',
    start: 'Starten',
    cancel: 'Abbrechen',
    close: 'Schließen',
    back: 'Zurück',
    tryAgain: 'Erneut versuchen',
    delete: 'Löschen',
    'row.saved': 'gespeicherter Workspace',
    'row.temporary': 'temporäre Session',
    'row.startedAgo': 'gestartet {time}',
    'row.lastUsedAgo': 'zuletzt genutzt {time}',
    'life.stopsIdle': 'Stoppt um {time} bei Inaktivität',
    'life.stopsMax': 'Stoppt um {time} (Zeitlimit)',
    'life.filesDeleted': ', danach werden die Dateien gelöscht',
    'life.deletesOn': 'Wird am {date} gelöscht',
    'life.unlessStart': ', es sei denn, du startest sie',
    'delete.title': '{title} löschen?',
    'delete.text': 'Alle Dateien dieses Workspace werden endgültig gelöscht und können nicht wiederhergestellt werden.',
    'delete.running': 'Die geöffnete IDE wird gestoppt.',
    'delete.retry': 'Das Löschen hat nicht geklappt. Versuche es gleich noch einmal.',
    'delete.failed': 'Der Workspace konnte nicht gelöscht werden.',
    'launch.sending': 'Anfrage wird gesendet',
    'launch.accepted': 'Anfrage angenommen',
    'launch.starting': 'Deine Session startet',
    'launch.opening': 'Die IDE wird geöffnet',
    'launch.estimate': 'Meist in etwa {n} Sekunden bereit.',
    'launch.steps': 'Fortschritt',
    'limit.titleOne': 'Du hast bereits eine laufende Session',
    'limit.title': 'Du hast bereits {n} laufende Sessions',
    'limit.text': 'Lösche eine, um eine neue zu starten, oder mach in einer dieser weiter.',
    'error.capacity-exhausted': 'Der Cluster ist gerade voll. Bitte versuche es in ein paar Minuten erneut.',
    'error.persistence-not-allowed': 'Dieses Template unterstützt den gewünschten Speichermodus nicht.',
    'error.template-not-found': 'Dieses Template gibt es nicht.',
    'error.start-failed': 'Die Session konnte nicht gestartet werden.',
    'error.rate-limited': 'Zu viele Anfragen. Bitte warte kurz und versuche es erneut.',
    'error.workspace-limit-reached':
        'Du hast die maximale Zahl gespeicherter Workspaces erreicht. Lösche einen, den du nicht mehr brauchst, und versuche es erneut.',
    'error.unauthorized': 'Deine Anmeldung ist abgelaufen. Lade die Seite neu, um dich anzumelden.',
    'error.forbidden': 'Du darfst mit diesem Template keine Session starten.',
    'error.unreachable': 'Der Dienst ist nicht erreichbar.',
    'error.connection-lost': 'Die Verbindung zum Dienst ist abgebrochen.',
    'error.no-address': 'Die Session hat keine gültige Adresse.',
    'error.host-not-allowed':
        'Repositories von {host} können hier nicht geöffnet werden. Frag dein Kursteam nach einem Link zu einem freigegebenen Repository.',
    'error.invalid-input': 'Der Link enthält einen Wert, den dieses Template nicht annimmt.',
    'error.generic': 'Etwas ist schiefgelaufen.',
    startFailed: 'Die Seite konnte nicht gestartet werden. Bitte lade sie neu.',
    'footer.version': 'EduIDE {version}',
    'footer.github': 'GitHub',
    'footer.bug': 'Fehler melden',
    'footer.imprint': 'Impressum',
    'footer.privacy': 'Datenschutz',
    'footer.status': 'Status',
    'menu.admin': 'Admin',
    'legal.imprint': 'Impressum',
    'legal.privacy': 'Datenschutz',
    'legal.loading': 'Wird geladen...',
    'legal.failed': 'Diese Seite ist nicht verfügbar.',
    'legal.home': 'Zurück zu EduIDE',
    'menu.git': 'Git-Konten',
    'git.repos.title': 'Deine Repositories',
    'git.repos.search': 'Repositories suchen',
    'git.repos.loading': 'Repositories werden geladen...',
    'git.repos.empty': 'Keine Repositories gefunden.',
    'git.repos.failed': 'Die Repositories konnten nicht geladen werden. Versuche es später erneut.',
    'git.repos.private': 'privat',
    'git.repos.updated': 'aktiv {time}',
    'git.repos.connect': 'Verbinde ein Git-Konto, um deine Repositories hier zu sehen und in EduIDE zu öffnen.',
    'git.title': 'Git-Konten',
    'git.experimental': 'Experimentell',
    'git.experimental.hint': 'Diese Funktion ist neu und kann sich noch ändern.',
    'git.intro':
        'Verbinde ein Konto, um deine privaten Repositories in EduIDE zu nutzen. EduIDE verwendet es nur für das Repository, mit dem eine Session gestartet wurde, und für Repositories, die du freigibst. Das Token bleibt auf dem EduIDE-Server und gelangt nie in die IDE.',
    'git.logged':
        'EduIDE protokolliert Pushes und abgelehnte Git-Anfragen. Die Verbindung bleibt, bis du sie trennst, und wird nach der Inaktivitätsdauer des Anbieters entfernt.',
    'git.connect': 'Verbinden',
    'git.connectLabel': '{name} verbinden',
    'git.disconnect': 'Trennen',
    'git.disconnectLabel': '{name} trennen',
    'git.notConnected': 'Nicht verbunden',
    'git.connectedAs': 'Verbunden als {login}',
    'git.disconnectTitle': '{name} trennen?',
    'git.disconnectText':
        'EduIDE löscht das gespeicherte Token und widerruft es beim Anbieter. Laufende Sessions verlieren innerhalb von Sekunden den Zugriff auf deine privaten Repositories.',
    'git.loading': 'Einen Moment...',
    'git.callback.working': 'Dein Konto wird verbunden...',
    'git.callback.success': 'Konto {login} verbunden. Du wirst zurückgebracht...',
    'git.callback.missing': 'Es gibt nichts abzuschließen. Starte die Verbindung erneut.',
    'git.callback.home': 'Zurück zu EduIDE',
    'git.gate.checking': 'Das Repository wird geprüft...',
    'git.gate.connectTitle': 'Dieses Repository braucht dein {name}-Konto',
    'git.gate.connectText': 'Verbinde dein Konto, um fortzufahren. Das Repository kann auch nicht existieren, oder der Link ist falsch.',
    'git.gate.noAccessTitle': 'Kein Zugriff auf dieses Repository',
    'git.gate.noAccessLogin': 'Das Repository existiert nicht, oder dein {name}-Konto {login} hat keinen Zugriff darauf.',
    'git.gate.noAccess': 'Das Repository existiert nicht, oder dein verbundenes {name}-Konto hat keinen Zugriff darauf.',
    'git.gate.switch': 'Anderes Konto verbinden',
    'git.gate.switchHint': 'Für ein anderes Konto melde dich zuerst bei {name} ab und verbinde dann. Das neue Konto ersetzt das alte.',
    'git.pick.title': '{repo} öffnen',
    'git.pick.text': 'Wähle ein Template für dieses Repository.',
    'git.pick.unknown': 'Das Template {name} aus dem Link gibt es nicht.',
    'git.pick.none': 'Kein Template kann ein Repository öffnen.',
    'git.approve.title': 'Git-Zugriff für eine Session erlauben?',
    'git.approve.session': 'Session',
    'git.approve.repo': 'Repository',
    'git.approve.sessionRepo': 'Gestartet mit Repository',
    'git.approve.access': 'Angefragter Zugriff',
    'git.approve.read': 'Lesen (Clone und Fetch)',
    'git.approve.write': 'Lesen und Schreiben (Clone, Fetch und Push)',
    'git.approve.warn': 'Erlaube das nur, wenn du gerade selbst in dieser Session einen Git-Befehl ausgeführt hast.',
    'git.approve.allow': 'Erlauben',
    'git.approve.decline': 'Ablehnen',
    'git.approve.done': 'Freigegeben. Du kannst zur IDE zurückgehen und den Git-Befehl wiederholen.',
    'git.approve.declined': 'Nichts wurde freigegeben. Du kannst diese Seite schließen.',
    'git.approve.invalid': 'Dieser Link ist ungültig. Nichts wurde freigegeben.',
    'git.approve.started': 'gestartet {time}',
    'git.approve.list': 'Freigegebene Repositories',
    'git.approve.start': 'Mit dieser Session gestartet',
    'git.approve.none': 'Keine Repositories freigegeben.',
    'git.approve.remove': 'Entfernen',
    'git.approve.removeLabel': '{repo} entfernen',
    'git.error.git-invalid-state':
        'Die Verbindung konnte nicht abgeschlossen werden: Sie wurde von einem anderen Konto gestartet oder ist ungültig. Starte sie erneut.',
    'git.error.git-state-expired': 'Die Verbindung hat zu lange gedauert. Starte sie erneut.',
    'git.error.git-denied': 'Der Anbieter hat deine Erlaubnis nicht erhalten, deshalb wurde nichts verbunden.',
    'git.error.git-provider-error': 'Der Anbieter hat die Verbindung nicht akzeptiert. Versuche es später erneut.',
    'git.error.git-approval-disabled': 'Diese Installation erlaubt keine Freigabe weiterer Repositories.',
    'git.error.git-access-not-allowed': 'Diese Installation erlaubt diese Zugriffsart nicht. Pushen geht nur im Repository der Session.',
    'git.error.git-approval-limit': 'Diese Session hat die Höchstzahl freigegebener Repositories erreicht. Entferne zuerst eines.',
    'git.error.git-not-connected': 'Du hast kein Konto bei diesem Repository-Host. Verbinde es zuerst.',
    'git.error.git-not-a-provider': 'Dieser Host ist kein Git-Anbieter dieser Installation.',
    'git.error.not-found': 'Nicht gefunden: Die Session gibt es nicht, sie gehört dir nicht, oder sie ist beendet.',
    'git.error.invalid-input': 'Die Repository-Adresse ist ungültig.',
    'git.error.rate-limited': 'Zu viele Anfragen. Bitte warte kurz und versuche es erneut.',
    'git.error.unauthorized': 'Deine Anmeldung ist abgelaufen. Lade die Seite neu, um dich anzumelden.',
    'git.error.unreachable': 'Der Dienst ist nicht erreichbar.',
    'git.error.generic': 'Etwas ist schiefgelaufen.'
};

export type Lang = 'en' | 'de';
export const LANGS: Lang[] = ['en', 'de'];
const MESSAGES: Record<Lang, Record<MessageKey, string>> = { en, de };
const STORAGE_KEY = 'lang';

export type Translate = (key: MessageKey, params?: Record<string, string | number>) => string;

export type Params = Record<string, string | number>;

export function fill(text: string, params?: Params): string {
    return text.replace(/\{(\w+)\}/g, (whole, name: string) => (name in (params ?? {}) ? String(params?.[name]) : whole));
}

export function translate(lang: Lang, key: MessageKey, params?: Params): string {
    return fill(MESSAGES[lang][key], params);
}

/** A separate dictionary for a lazily loaded page, so its strings stay out of the main bundle. */
export function makeText<K extends string>(
    enText: Record<K, string>,
    deText: Record<K, string>
): (lang: Lang, key: K, params?: Params) => string {
    // A key from a newer server (a new phase or reason) has no text yet: show its last part instead of crashing.
    return (lang, key, params) => fill((lang === 'de' ? deText : enText)[key] ?? key.split('.').pop() ?? key, params);
}

export function hasMessage(key: string): key is MessageKey {
    return key in en;
}

export function detectLang(navigatorLang: string | undefined, stored: string | undefined): Lang {
    if (stored === 'en' || stored === 'de') {
        return stored;
    }
    return navigatorLang?.toLowerCase().startsWith('de') ? 'de' : 'en';
}

export function loadLang(): Lang {
    let stored: string | undefined;
    try {
        stored = localStorage.getItem(STORAGE_KEY) ?? undefined;
    } catch {
        // Blocked storage only means the choice is not remembered.
    }
    return detectLang(navigator.language, stored);
}

export function saveLang(lang: Lang): void {
    try {
        localStorage.setItem(STORAGE_KEY, lang);
    } catch {
        // See loadLang.
    }
}

export interface I18n {
    lang: Lang;
    setLang: (lang: Lang) => void;
    t: Translate;
}

export const I18nContext = createContext<I18n | undefined>(undefined);

export function useI18n(): I18n {
    const value = useContext(I18nContext);
    if (!value) {
        throw new Error('useI18n must be used within an I18nProvider');
    }
    return value;
}
