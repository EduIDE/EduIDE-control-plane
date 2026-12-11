import { test } from "node:test";
import assert from "node:assert/strict";
import http from "node:http";
import { AgentClient, approveTarget, linkTarget, noticeText, type LocalSession, type Notice } from "../src/agent";

function fakeAgent() {
  let session: LocalSession = { version: 0, claimed: false };
  let failNext = 0;
  let hangNext = 0;
  const pending: Array<() => void> = [];
  const heartbeats: number[] = [];
  const milestones: unknown[] = [];
  const queries: string[] = [];
  const server = http.createServer((req, res) => {
    if (req.method === "POST" && req.url === "/v1/milestones") {
      let body = "";
      req.on("data", (d) => (body += d));
      req.on("end", () => {
        milestones.push(JSON.parse(body));
        res.writeHead(204).end();
      });
      return;
    }
    if (req.method === "POST" && req.url === "/v1/heartbeat") {
      heartbeats.push(Date.now());
      res.writeHead(204).end();
      return;
    }
    queries.push(req.url ?? "");
    if (hangNext > 0) {
      hangNext--;
      return;
    }
    if (failNext > 0) {
      failNext--;
      res.writeHead(503).end();
      return;
    }
    const after = Number(new URL(req.url!, "http://x").searchParams.get("after"));
    const reply = () => {
      res.writeHead(200, { "content-type": "application/json" }).end(JSON.stringify(session));
    };
    if (session.version > after) {
      reply();
    } else {
      pending.push(reply);
    }
  });
  return {
    server,
    heartbeats,
    milestones,
    queries,
    fail: (n: number) => (failNext = n),
    hang: (n: number) => (hangNext = n),
    set(s: LocalSession) {
      session = s;
      pending.splice(0).forEach((p) => p());
    },
    async listen() {
      await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
      return `http://127.0.0.1:${(server.address() as { port: number }).port}`;
    },
    close() {
      pending.splice(0).forEach((p) => p());
      server.closeAllConnections();
      server.close();
    },
  };
}

async function until(cond: () => boolean, ms = 3000) {
  const end = Date.now() + ms;
  while (!cond()) {
    assert.ok(Date.now() < end, "condition not met in time");
    await new Promise((r) => setTimeout(r, 10));
  }
}

async function setup(opts: { pollTimeoutSec?: number; now?: () => number } = {}) {
  const agent = fakeAgent();
  const notices: Notice[] = [];
  const c = new AgentClient({
    baseUrl: await agent.listen(),
    onNotice: (n) => notices.push(n),
    pollTimeoutSec: 1,
    minBackoffMs: 10,
    ...opts,
  });
  c.start();
  return { agent, c, notices, done: async () => (await c.stop(), agent.close()) };
}

test("getEnv and getEnvState return at once and follow the agent state", async () => {
  const { agent, c, done } = await setup();
  assert.deepEqual(c.getEnvState(), { injected: false, environment: {} });
  assert.deepEqual(c.getEnv(["A"]), {});
  agent.set({ version: 1, claimed: true, data: { A: "1", B: "2" } });
  await until(() => c.getEnvState().injected);
  assert.deepEqual(c.getEnv(["A", "MISSING", "toString"]), { A: "1" });
  assert.deepEqual(c.getEnvState(), { injected: true, environment: { A: "1", B: "2" } });
  await done();
});

test("claimed without data counts as injected", async () => {
  const { agent, c, done } = await setup();
  agent.set({ version: 1, claimed: true });
  await until(() => c.getEnvState().injected);
  assert.deepEqual(c.getEnvState(), { injected: true, environment: {} });
  await done();
});

test("notices shown once, polls use latest version", async () => {
  const { agent, c, notices, done } = await setup();
  const n: Notice = { kind: "idle-warning", message: "idle" };
  agent.set({ version: 1, claimed: true, data: {}, notices: [n] });
  await until(() => notices.length === 1);
  agent.set({ version: 2, claimed: true, data: {}, notices: [n, { kind: "info", message: "hi" }] });
  await until(() => agent.queries.some((q) => q.startsWith("/v1/session?after=2&timeout=1")));
  assert.deepEqual(notices.map((x) => x.kind), ["idle-warning", "info"]);
  assert.ok(c.getEnvState().injected);
  await done();
});

test("git-approval notices keep their link and are shown once per link", async () => {
  const { agent, notices, done } = await setup();
  const a: Notice = { kind: "git-approval", message: "Approve access to https://h/o/a for this session?", url: "https://ide.test/?session=s&approveRepo=a" };
  const b: Notice = { ...a, url: "https://ide.test/?session=s&approveRepo=b" };
  agent.set({ version: 1, claimed: true, data: {}, notices: [a] });
  await until(() => notices.length === 1);
  agent.set({ version: 2, claimed: true, data: {}, notices: [a, b] });
  await until(() => notices.length === 2);
  agent.set({ version: 3, claimed: true, data: {}, notices: [a, b] });
  await until(() => agent.queries.some((q) => q.startsWith("/v1/session?after=3")));
  assert.deepEqual(notices.map((x) => x.url), [a.url, b.url]);
  await done();
});

test("a notice with an end time is not shown again after a reload", async () => {
  const mem = new Map<string, unknown>();
  const store = {
    get: <T>(k: string, f: T) => (mem.has(k) ? (mem.get(k) as T) : f),
    update: async (k: string, v: unknown) => void mem.set(k, v),
  };
  const n: Notice = { kind: "idle-warning", message: "idle", at: "2030-01-01T00:00:00Z" };
  const runOnce = async (notice: Notice) => {
    const agent = fakeAgent();
    const shown: Notice[] = [];
    const c = new AgentClient({ baseUrl: await agent.listen(), onNotice: (x) => shown.push(x), store, pollTimeoutSec: 1, minBackoffMs: 10 });
    c.start();
    agent.set({ version: 1, claimed: true, data: {}, notices: [notice] });
    await until(() => c.getEnvState().injected);
    await c.stop();
    await agent.close();
    return shown;
  };
  assert.equal((await runOnce(n)).length, 1);
  assert.equal((await runOnce(n)).length, 0);
  assert.equal((await runOnce({ ...n, at: "2030-01-01T01:00:00Z" })).length, 1);
});

test("backs off on errors and recovers", async () => {
  const { agent, c, done } = await setup();
  agent.fail(3);
  agent.set({ version: 1, claimed: true, data: { A: "1" } });
  await until(() => c.getEnvState().injected);
  assert.ok(agent.queries.length >= 4);
  await done();
});

test("a hung poll times out and the loop retries", async () => {
  const { agent, c, done } = await setup({ pollTimeoutSec: 0 });
  agent.hang(1);
  agent.set({ version: 1, claimed: true, data: { A: "1" } });
  await until(() => c.getEnvState().injected, 5000);
  assert.ok(agent.queries.length >= 2);
  await done();
});

test("heartbeat is throttled, force bypasses", async () => {
  let t = 1_000_000;
  const { agent, c, done } = await setup({ now: () => t });
  await c.heartbeat();
  await c.heartbeat();
  t += 61_000;
  await c.heartbeat();
  await c.heartbeat(true);
  assert.equal(agent.heartbeats.length, 3);
  await done();
});

test("stop ends the loop while a poll is pending", async () => {
  const { done } = await setup();
  await new Promise((r) => setTimeout(r, 50));
  await done();
});

test("milestone is sent once per name with name and RFC3339 timestamp", async () => {
  const { agent, c, done } = await setup();
  await c.milestone("plugin-host-started", "2026-01-02T03:04:05.678Z");
  await c.milestone("plugin-host-started");
  await c.milestone("workspace-ready");
  assert.equal(agent.milestones.length, 2);
  assert.deepEqual(agent.milestones[0], { name: "plugin-host-started", at: "2026-01-02T03:04:05.678Z" });
  const m = agent.milestones[1] as { name: string; at: string };
  assert.equal(m.name, "workspace-ready");
  assert.match(m.at, /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$/);
  await done();
});

test("milestone swallows network errors", async () => {
  const c = new AgentClient({ baseUrl: "http://127.0.0.1:1", onNotice: () => {} });
  await c.milestone("plugin-host-started");
});

test("first-input is sent with the first heartbeat only", async () => {
  let t = 1_000_000;
  const { agent, c, done } = await setup({ now: () => t });
  await c.heartbeat();
  t += 61_000;
  await c.heartbeat();
  await until(() => agent.milestones.length === 1);
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(agent.milestones.length, 1);
  assert.equal((agent.milestones[0] as { name: string }).name, "first-input");
  await done();
});

test("the Approve button opens only an http(s) link of a git-approval notice", () => {
  const n = (url?: string, kind: Notice["kind"] = "git-approval"): Notice => ({ kind, message: "m", url });
  assert.equal(approveTarget(n("https://ide.test/?a=1")), "https://ide.test/?a=1");
  assert.equal(approveTarget(n("http://localhost:3000/?a=1")), "http://localhost:3000/?a=1");
  for (const bad of ["javascript:alert(1)", "file:///etc/passwd", "vscode://x/y", "//ide.test/x", "ide.test", ""]) {
    assert.equal(approveTarget(n(bad)), undefined, bad);
  }
  assert.equal(approveTarget(n(undefined)), undefined);
  assert.equal(approveTarget(n("https://ide.test/", "info")), undefined);
});

test("the poll asks for approval notices", async () => {
  const { agent, done } = await setup();
  await until(() => agent.queries.length > 0);
  assert.match(agent.queries[0], /[?&]approvals=1(&|$)/);
  await done();
});

test("an info notice with an id shows once, also across reloads and repeated polls", async () => {
  const mem = new Map<string, unknown>();
  const store = {
    get: <T>(k: string, f: T) => (mem.has(k) ? (mem.get(k) as T) : f),
    update: async (k: string, v: unknown) => void mem.set(k, v),
  };
  const n: Notice = { kind: "info", message: "maintenance", id: "a.1" };
  const runOnce = async (notices: Notice[], polls = 1) => {
    const agent = fakeAgent();
    const shown: Notice[] = [];
    const c = new AgentClient({ baseUrl: await agent.listen(), onNotice: (x) => shown.push(x), store, pollTimeoutSec: 1, minBackoffMs: 10 });
    c.start();
    for (let v = 1; v <= polls; v++) {
      agent.set({ version: v, claimed: true, data: {}, notices });
      await until(() => c.getEnvState().injected);
      await new Promise((r) => setTimeout(r, 30));
    }
    await c.stop();
    await agent.close();
    return shown;
  };
  assert.equal((await runOnce([n], 3)).length, 1);
  assert.equal(mem.get("eduide.shownNotices") instanceof Array && (mem.get("eduide.shownNotices") as string[]).includes("info|a.1"), true);
  assert.equal((await runOnce([n])).length, 0);
  assert.equal((await runOnce([{ ...n, id: "a.2" }])).length, 1);
});

test("the same message with a new id shows again; start and soon of one revision both show once", async () => {
  const mem = new Map<string, unknown>();
  const store = {
    get: <T>(k: string, f: T) => (mem.has(k) ? (mem.get(k) as T) : f),
    update: async (k: string, v: unknown) => void mem.set(k, v),
  };
  const notice = (id: string): Notice => ({ kind: "info", message: "maintenance", id });
  const agent = fakeAgent();
  const shown: Notice[] = [];
  const c = new AgentClient({ baseUrl: await agent.listen(), onNotice: (x) => shown.push(x), store, pollTimeoutSec: 1, minBackoffMs: 10 });
  c.start();
  const poll = async (v: number, notices: Notice[]) => {
    agent.set({ version: v, claimed: true, data: {}, notices });
    await new Promise((r) => setTimeout(r, 60));
  };
  await poll(1, [notice("a.1:start")]);
  await poll(2, [notice("a.1:start"), notice("a.1:soon")]);
  await poll(3, [notice("a.1:start"), notice("a.1:soon"), notice("a.2:start")]);
  await c.stop();
  await agent.close();
  assert.deepEqual(shown.map((x) => x.id), ["a.1:start", "a.1:soon", "a.2:start"]);
  // a reload shows neither of them again
  const again: Notice[] = [];
  const agent2 = fakeAgent();
  const c2 = new AgentClient({ baseUrl: await agent2.listen(), onNotice: (x) => again.push(x), store, pollTimeoutSec: 1, minBackoffMs: 10 });
  c2.start();
  await poll2(agent2, [notice("a.1:start"), notice("a.1:soon")]);
  await c2.stop();
  await agent2.close();
  assert.equal(again.length, 0);
});

async function poll2(agent: ReturnType<typeof fakeAgent>, notices: Notice[]) {
  agent.set({ version: 1, claimed: true, data: {}, notices });
  await new Promise((r) => setTimeout(r, 60));
}

test("noticeText appends the event window in the given locale and zone", () => {
  // ICU versions differ on commas between en-GB date parts, so commas are ignored.
  const text = (n: Notice, l: string, z: string) => noticeText(n, l, z).replace(/,/g, "");
  const base: Notice = { kind: "info", message: "Maintenance" };
  const sameDay = { ...base, eventStartsAt: "2026-12-11T18:00:00Z", eventEndsAt: "2026-12-11T20:00:00Z" };
  assert.equal(text(sameDay, "en-GB", "UTC"), "Maintenance (Fri 11 Dec 18:00-20:00 UTC)");
  assert.match(text(sameDay, "de", "UTC"), /^Maintenance \(Fr\.? 11\. Dez\.? 18:00-20:00 UTC\)$/);
  const nextDay = { ...sameDay, eventEndsAt: "2026-12-12T02:00:00Z" };
  assert.equal(text(nextDay, "en-GB", "UTC"), "Maintenance (Fri 11 Dec 18:00 - Sat 12 Dec 02:00 UTC)");
  assert.equal(text(nextDay, "en-GB", "Europe/Berlin"), "Maintenance (Fri 11 Dec 19:00 - Sat 12 Dec 03:00 CET)");
  const acrossDst = { ...base, eventStartsAt: "2026-10-25T00:30:00Z", eventEndsAt: "2026-10-25T02:30:00Z" };
  assert.equal(text(acrossDst, "en-GB", "Europe/Berlin"), "Maintenance (Sun 25 Oct 02:30 CEST-03:30 CET)");
  assert.equal(text({ ...base, eventStartsAt: sameDay.eventStartsAt }, "en-GB", "UTC"), "Maintenance");
  assert.equal(text({ ...base, eventStartsAt: "x", eventEndsAt: "y" }, "en-GB", "UTC"), "Maintenance");
  assert.equal(noticeText(sameDay, "not a locale!!", "UTC").startsWith("Maintenance ("), true);
});

test("noticeText escapes Markdown, so the IDE shows the announcement literally", () => {
  const n: Notice = { kind: "info", message: "Sign in: [https://a.example](https://b.example) **now** `x` <b> a_b \\ ~~" };
  assert.equal(noticeText(n, "en-GB", "UTC"), "Sign in: \\[https://a.example\\](https://b.example) \\*\\*now\\*\\* \\`x\\` \\<b\\> a\\_b \\\\ \\~\\~");
  const ev = { ...n, message: "[a](https://b.example)", eventStartsAt: "2026-12-11T18:00:00Z", eventEndsAt: "2026-12-11T20:00:00Z" };
  assert.equal(noticeText(ev, "en-GB", "UTC").startsWith("\\[a\\](https://b.example) ("), true);
});

test("linkTarget accepts only http(s) links on info notices", () => {
  const n = (link?: string): Notice => ({ kind: "info", message: "m", link });
  assert.equal(linkTarget(n("https://eduide.test/status")), "https://eduide.test/status");
  assert.equal(linkTarget(n("http://eduide.test/")), "http://eduide.test/");
  for (const bad of ["javascript:alert(1)", "file:///etc/passwd", "ftp://x", "//x.test", "", "HTTPS://eduide.test/", "https://u:p@eduide.test/", "https://eduide.test/a b", "https://#x", "https://?q=1", "https://user@eduide.test", "https://eduide.test/" + "a".repeat(2040)]) {
    assert.equal(linkTarget(n(bad)), undefined, bad);
  }
  for (const ok of ["https://example.org?email=a@b", "https://example.org/%ZZ", "https://example.org/" + "é".repeat(1100)]) {
    assert.equal(linkTarget(n(ok)), ok, ok);
  }
  assert.equal(linkTarget(n(undefined)), undefined);
});
