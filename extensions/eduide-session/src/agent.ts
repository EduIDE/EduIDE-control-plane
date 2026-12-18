export interface Notice {
  kind: "idle-warning" | "max-warning" | "info" | "git-approval";
  message: string;
  at?: string;
  // Only with git-approval: the landing page link that approves a repository for this session.
  url?: string;
  // Only with info: id for dedupe across reloads, optional http(s) link and event window (RFC3339).
  id?: string;
  link?: string;
  eventStartsAt?: string;
  eventEndsAt?: string;
}

export interface LocalSession {
  version: number;
  claimed: boolean;
  data?: Record<string, string>;
  notices?: Notice[];
}

export interface EnvState {
  injected: boolean;
  environment: Record<string, string>;
}

export interface AgentClientOptions {
  baseUrl: string;
  onNotice: (n: Notice) => void;
  // Remembers shown notices across IDE reloads (a VS Code Memento such as globalState).
  store?: { get<T>(key: string, fallback: T): T; update(key: string, value: unknown): Thenable<void> | Promise<void> };
  pollTimeoutSec?: number;
  minBackoffMs?: number;
  maxBackoffMs?: number;
  heartbeatIntervalMs?: number;
  now?: () => number;
  // Runs once the session is claimed, and again after the agent was unreachable, before the launch data is handed out.
  beforeExpose?: () => Promise<void>;
}

// The link the Approve button opens: only an http(s) URL, never another scheme.
export function approveTarget(n: Notice): string | undefined {
  return n.kind === "git-approval" && n.url && /^https?:\/\//i.test(n.url) ? n.url : undefined;
}

// The link the Open link button opens: only an http(s) URL.
export function linkTarget(n: Notice): string | undefined {
  return n.kind === "info" && n.link && [...n.link].length <= 2048 && /^https?:\/\/[^\s@/?#]+([/?#]\S*)?$/.test(n.link) ? n.link : undefined;
}

// Theia renders notification text as inline Markdown. Announcements are plain text (ADR 0025), so the characters
// that start Markdown are escaped: a link text must never name another site than its target.
export const plainText = (s: string): string => s.replace(/[\\`*_[\]<>~]/g, "\\$&");

// Message plus the event window in the given locale and time zone, e.g. "Msg (Fri, 12 Dec, 18:00-20:00 UTC)". The zone is the one of the extension host, so it is named.
export function noticeText(n: Notice, locale?: string, timeZone?: string): string {
  if (n.kind !== "info" || !n.eventStartsAt || !n.eventEndsAt) {
    return plainText(n.message);
  }
  const a = new Date(n.eventStartsAt);
  const b = new Date(n.eventEndsAt);
  if (isNaN(a.getTime()) || isNaN(b.getTime())) {
    return plainText(n.message);
  }
  const make = (l?: string) => ({
    day: new Intl.DateTimeFormat(l, { weekday: "short", day: "numeric", month: "short", timeZone }),
    time: new Intl.DateTimeFormat(l, { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone }),
    zone: new Intl.DateTimeFormat(l, { timeZoneName: "short", timeZone }),
  });
  let f;
  try {
    f = make(locale);
  } catch {
    f = make(undefined);
  }
  const full = (d: Date) => `${f.day.format(d)}, ${f.time.format(d)}`;
  const zoneOf = (d: Date) => f.zone.formatToParts(d).find((p) => p.type === "timeZoneName")?.value;
  const za = zoneOf(a);
  const zb = zoneOf(b);
  const tag = (z?: string) => (z ? ` ${z}` : "");
  const sameDay = f.day.format(a) === f.day.format(b);
  const end = sameDay ? f.time.format(b) : full(b);
  const sep = sameDay ? "-" : " - ";
  // A window across a DST change names the zone of each end, e.g. "02:30 CEST-02:30 CET".
  const window = za === zb ? `${full(a)}${sep}${end}${tag(zb)}` : `${full(a)}${tag(za)}${sep}${end}${tag(zb)}`;
  return `${plainText(n.message)} (${window})`;
}

const STORE_KEY = "eduide.shownNotices";
const MAX_REMEMBERED = 32;
// The id is part of the key: the same message with a new id (other trigger or revision) must show again.
const noticeKey = (n: Notice) => `${n.kind}|${n.id ?? ""}|${n.at ?? ""}|${n.url ?? ""}|${n.message}`;

export class AgentClient {
  private version = 0;
  private session: LocalSession = { version: 0, claimed: false };
  private seen = new Set<string>();
  private milestones = new Set<string>();
  private lastHeartbeat = -Infinity;
  private abort = new AbortController();
  private stopped = false;
  private needSync = true;
  private loop?: Promise<void>;

  constructor(private readonly o: AgentClientOptions) {}

  start(): void {
    this.loop = this.run();
  }

  async stop(): Promise<void> {
    this.stopped = true;
    this.abort.abort();
    await this.loop;
  }

  // The agent stores launch data atomically with the claim, so claimed means injected.
  getEnvState(): EnvState {
    return { injected: this.session.claimed, environment: { ...this.session.data } };
  }

  // Same as the data bridge: returns at once with the requested keys that are set.
  getEnv(keys: string[]): Record<string, string> {
    const env = this.session.data ?? {};
    return Object.fromEntries(keys.filter((k) => Object.hasOwn(env, k)).map((k) => [k, env[k]]));
  }

  // Sends a heartbeat unless one went out within the interval. force skips the throttle.
  async heartbeat(force = false): Promise<void> {
    const now = (this.o.now ?? Date.now)();
    if (!force && now - this.lastHeartbeat < (this.o.heartbeatIntervalMs ?? 60000)) {
      return;
    }
    this.lastHeartbeat = now;
    // The first heartbeat that goes out marks the first user input.
    void this.milestone("first-input");
    try {
      const r = await fetch(`${this.o.baseUrl}/v1/heartbeat`, {
        method: "POST",
        signal: this.abort.signal,
      });
      if (!r.ok) {
        this.lastHeartbeat = -Infinity;
      }
    } catch {
      this.lastHeartbeat = -Infinity;
    }
  }

  // Reports a milestone once per name. The agent keeps the first report, so errors are ignored after one retry.
  async milestone(name: string, at: string = new Date().toISOString()): Promise<void> {
    if (this.milestones.has(name)) {
      return;
    }
    this.milestones.add(name);
    for (let i = 0; i < 2; i++) {
      try {
        await fetch(`${this.o.baseUrl}/v1/milestones`, {
          method: "POST",
          headers: { "content-type": "application/json" },
          body: JSON.stringify({ name, at }),
          signal: this.abort.signal,
        });
        return;
      } catch {
        // retry once on network failure
      }
    }
  }

  private apply(s: LocalSession) {
    this.session = s;
    this.version = s.version;
    for (const n of s.notices ?? []) {
      const k = noticeKey(n);
      if (this.seen.has(k)) {
        continue;
      }
      this.seen.add(k);
      // Notices with an end time are remembered by kind and end time; the end time ends their relevance.
      // Info notices with an id are remembered by id, independent of at.
      const pk = n.kind === "info" && n.id ? `info|${n.id}` : n.at ? `${n.kind}|${n.at}` : undefined;
      const shown = pk ? this.o.store?.get<string[]>(STORE_KEY, []) ?? [] : [];
      if (pk && shown.includes(pk)) {
        continue;
      }
      if (pk) {
        void this.o.store?.update(STORE_KEY, [...shown, pk].slice(-MAX_REMEMBERED));
      }
      this.o.onNotice(n);
    }
  }

  private async run(): Promise<void> {
    const min = this.o.minBackoffMs ?? 500;
    const max = this.o.maxBackoffMs ?? 15000;
    let backoff = min;
    const timeout = this.o.pollTimeoutSec ?? 30;
    while (!this.stopped) {
      try {
        const r = await fetch(
          `${this.o.baseUrl}/v1/session?after=${this.version}&timeout=${timeout}&approvals=1`,
          // A hung agent must not stall the loop forever.
          { signal: AbortSignal.any([this.abort.signal, AbortSignal.timeout((timeout + 1) * 2000)]) },
        );
        if (!r.ok) {
          throw new Error(`status ${r.status}`);
        }
        const s = (await r.json()) as LocalSession;
        // Other extensions read the launch data through the commands. They must not see it before Git is set up.
        if (s.claimed && this.needSync) {
          this.needSync = false;
          await this.o.beforeExpose?.().catch(() => undefined);
        }
        this.apply(s);
        backoff = min;
      } catch {
        if (this.stopped) {
          return;
        }
        this.needSync = true;
        await new Promise<void>((resolve) => {
          const onAbort = () => (clearTimeout(t), resolve());
          const t = setTimeout(() => {
            this.abort.signal.removeEventListener("abort", onAbort);
            resolve();
          }, backoff);
          this.abort.signal.addEventListener("abort", onAbort, { once: true });
        });
        backoff = Math.min(backoff * 2, max);
      }
    }
  }
}
