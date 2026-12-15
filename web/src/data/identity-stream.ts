// Identity invalidation stream — change keel-harness-v2 (identity realtime).
//
// The server exposes one tenant-local SSE tail, GET /v1/identity/events, whose
// frames are invalidation facts only: {kind, at}. This module is the single
// client of that route. It does not poll, and it never renders data: a fact
// makes the already-loaded stores re-read their ordinary, authorized endpoints,
// so every page shows the server's answer rather than a locally guessed patch.
//
// Lifecycle is keyed to auth:
//   - the books shell starts it once `auth=ok` and the account holds app.read;
//     the server refuses the route with 403 otherwise, and a 403 stops it;
//   - logout, a 401 or an account switch closes it (the store owns the session
//     and calls the closer installed here), so an old cookie is never replayed;
//   - a 401 is fenced by the session epoch the connection opened under: a
//     held answer from a replaced session cannot clear the one in force, while
//     a 401 carrying the live epoch (this session's token revoked) still does;
//   - a dropped connection reconnects with bounded exponential backoff.
//
// Frames for the same kind are coalesced in one short window: a burst of
// account writes produces one re-read, not one request per frame. The `all`
// kind is the cross-process fact: the server's tenant-file probe cannot name a
// projection, so it expands to every projection this client already loaded.
import { signal } from "nsh";
import type { FetchLike } from "./http";
import { can } from "./permissions";
import { store } from "./store";
import { identityAccess } from "./identity-access";
import { botAccess } from "./bots";
import { shares } from "./shares";
import { workNavigation } from "./work-navigation";

export type IdentityProjectionKind = "accounts" | "permissions" | "bots" | "teams" | "sessions" | "plugins";

/** One invalidation fact's kind. `all` is the coarse cross-process fact: the
 * tenant database file changed but the probe cannot name a projection, so every
 * loaded projection is re-read. */
export type IdentityEventKind = IdentityProjectionKind | "all";

export type IdentityStreamState = "idle" | "connecting" | "open" | "reconnecting" | "closed";

const KINDS: ReadonlySet<string> = new Set<IdentityProjectionKind>([
  "accounts",
  "permissions",
  "bots",
  "teams",
  "sessions",
  "plugins",
]);

const isKind = (value: unknown): value is IdentityEventKind =>
  typeof value === "string" && (value === "all" || KINDS.has(value));

/** One invalidation fact as the server sends it. */
export interface IdentityInvalidation {
  kind: IdentityEventKind;
  at?: string;
}

/** The minimal streaming transport `KeelHttp` already exposes. A fixture or a
 * hand-written test transport has no `url`/`transport`, and the stream stays
 * off there rather than guessing an endpoint. */
interface StreamTransport {
  url(path: string): string;
  transport(): FetchLike;
}

/** The coalescing window: one re-read per kind per burst of events. */
const FLUSH_DELAY_MS = 40;

class IdentityStream {
  readonly state = signal<IdentityStreamState>("idle");
  /** The newest fact's server timestamp (tests and diagnostics). */
  readonly lastEventAt = signal<string | null>(null);

  private running = false;
  private generation = 0;
  private attempt = 0;
  private opened = false;
  /** A transport replacement forces one full catch-up on the next successful
   * open, even if this stream never opened on the old transport: the queued
   * facts and the gap both belong to the projections the replacement now
   * reads. Cleared once that open performed it. */
  private catchUpOnOpen = false;
  private controller: AbortController | null = null;
  private retryTimer: ReturnType<typeof setTimeout> | undefined;
  private flushTimer: ReturnType<typeof setTimeout> | undefined;
  private pending = new Set<IdentityProjectionKind>();
  /** Bumped on every start and stop. A flush that straddles a stop (logout,
   * account switch, 401) captured the previous session's kinds: it must not
   * write into the next session's stores. */
  private session = 0;

  /** Start or stop to match the auth stage. The shell calls this from its
   * effect, so a login starts the stream and a logout/401 finishes it. */
  sync(auth: string): void {
    if (auth !== "ok" || !can("app.read")) {
      this.stop();
      return;
    }
    this.start();
  }

  start(): void {
    if (this.running) return;
    const transport = store.identityStreamTransport();
    if (!transport) return;
    this.running = true;
    this.attempt = 0;
    this.generation += 1;
    this.session += 1;
    this.state.set("connecting");
    store.setIdentityStreamCloser(() => this.stop());
    void this.connect(this.generation);
  }

  /** Restart on a replacement transport without ending this stream's session:
   * abort the connection in force, keep the queued facts and the opened state,
   * and force one full catch-up on the next successful open. The old
   * connection is fenced by its own generation (and its own captured epoch),
   * so a late answer from it cannot clear the session the replacement serves. */
  restart(): void {
    if (!this.running) return;
    this.generation += 1;
    this.controller?.abort();
    this.controller = null;
    if (this.retryTimer !== undefined) clearTimeout(this.retryTimer);
    this.retryTimer = undefined;
    this.attempt = 0;
    this.catchUpOnOpen = true;
    this.state.set("connecting");
    void this.connect(this.generation);
  }

  stop(): void {
    if (!this.running && this.state() === "idle") return;
    this.running = false;
    this.generation += 1;
    // A flush already running for the previous session is invalidated here.
    this.session += 1;
    this.controller?.abort();
    this.controller = null;
    if (this.retryTimer !== undefined) clearTimeout(this.retryTimer);
    if (this.flushTimer !== undefined) clearTimeout(this.flushTimer);
    this.retryTimer = undefined;
    this.flushTimer = undefined;
    this.pending.clear();
    this.attempt = 0;
    this.opened = false;
    this.catchUpOnOpen = false;
    store.setIdentityStreamCloser(null);
    this.state.set("closed");
  }

  /** Test hook: stop and forget every timer/backlog (the singleton survives). */
  reset(): void {
    this.stop();
    this.state.set("idle");
    this.lastEventAt.set(null);
  }

  private live(generation: number): boolean {
    return this.running && generation === this.generation;
  }

  private async connect(generation: number): Promise<void> {
    if (!this.live(generation)) return;
    const transport = store.identityStreamTransport();
    if (!transport) {
      this.stop();
      return;
    }
    // The session this connection speaks for, captured per attempt and never
    // shared: a newer connection (a transport restart, a reconnect) must not
    // rewrite the epoch an older connection's held 401 is checked against. A
    // 401 carrying this epoch still reports a revoked token for the live
    // session; a stale one describes a session nobody holds.
    const epoch = store.currentSessionEpoch();
    const controller = new AbortController();
    this.controller = controller;
    try {
      const response = await transport.transport()(transport.url("/v1/identity/events"), {
        method: "GET",
        headers: { Accept: "text/event-stream" },
        signal: controller.signal,
      });
      if (!this.live(generation)) {
        controller.abort();
        return;
      }
      if (!response.ok) {
        // A dead session is not retryable: close first, then let the store show
        // the login gate. A missing key/route is a deployment fact, not a blip.
        if (response.status === 401) {
          // The connection speaks for the session it was opened under. If a
          // sign-in (or a teardown) has moved the store epoch since, this 401
          // describes a session nobody holds anymore: do not clear the one in
          // force, reopen the stream under it (a revoked token for *that*
          // session still clears below, because it carries the live epoch).
          if (epoch !== store.currentSessionEpoch()) {
            this.stop();
            this.sync(store.auth());
            return;
          }
          this.stop();
          store.identityStreamUnauthorized(epoch);
          return;
        }
        if (response.status === 403 || response.status === 404 || response.status === 405 || response.status === 501) {
          this.stop();
          return;
        }
        this.schedule(generation);
        return;
      }
      if (!response.body) {
        this.schedule(generation);
        return;
      }
      // A 200 that is not an SSE body is a proxy/static-host answer, not a
      // stream: retrying would spin forever. Production always names the type;
      // an opaque test transport may omit it.
      const contentType = response.headers?.get("content-type") ?? "";
      if (contentType && !contentType.includes("text/event-stream")) {
        this.stop();
        return;
      }
      this.attempt = 0;
      this.state.set("open");
      if (this.opened || this.catchUpOnOpen) {
        // Facts are not replayed. After a dropped connection (or a transport
        // replacement) re-read every loaded projection once so a change made
        // during the gap cannot leave a page stale until the next unrelated
        // mutation. A replacement forces this even when the stream never
        // opened on the old transport, because its queued facts and the gap
        // are exactly what the new transport must re-read.
        this.enqueueAll();
        this.opened = true;
        this.catchUpOnOpen = false;
      } else {
        this.opened = true;
      }
      await this.pump(response.body, generation);
      // A normal end (proxy close, server drain): reconnect. The next open
      // re-reads the loaded projections, so a fact lost in the gap is covered.
      if (this.live(generation)) this.schedule(generation);
    } catch {
      // A network failure or an aborted connection. abort() is our own stop;
      // live() then says so and the loop ends.
      if (this.live(generation)) this.schedule(generation);
    }
  }

  private schedule(generation: number): void {
    if (!this.live(generation)) return;
    const delay = Math.min(8000, 500 * Math.pow(1.7, this.attempt));
    this.attempt += 1;
    this.state.set("reconnecting");
    this.retryTimer = setTimeout(() => {
      this.retryTimer = undefined;
      void this.connect(generation);
    }, delay);
  }

  private async pump(body: ReadableStream<Uint8Array>, generation: number): Promise<void> {
    const reader = body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (!this.live(generation)) return;
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        buffer = buffer.replace(/\r\n/g, "\n");
        let boundary = buffer.indexOf("\n\n");
        while (boundary >= 0) {
          this.frame(buffer.slice(0, boundary));
          buffer = buffer.slice(boundary + 2);
          boundary = buffer.indexOf("\n\n");
        }
      }
      if (buffer.trim()) this.frame(buffer);
    } finally {
      try {
        reader.releaseLock();
      } catch {
        /* already released */
      }
    }
  }

  /** Parse one SSE frame. Heartbeats are comments and cost nothing. */
  private frame(text: string): void {
    let name = "message";
    const data: string[] = [];
    for (const line of text.split("\n")) {
      if (!line || line.startsWith(":")) continue;
      const colon = line.indexOf(":");
      const field = colon >= 0 ? line.slice(0, colon) : line;
      const value = colon >= 0 ? line.slice(colon + 1).replace(/^ /, "") : "";
      if (field === "event") name = value;
      else if (field === "data") data.push(value);
    }
    if (!data.length || (name !== "identity" && name !== "message")) return;
    let payload: unknown;
    try {
      payload = JSON.parse(data.join("\n"));
    } catch {
      return;
    }
    if (!payload || typeof payload !== "object") return;
    const record = payload as { kind?: unknown; at?: unknown };
    if (!isKind(record.kind)) return;
    if (typeof record.at === "string") this.lastEventAt.set(record.at);
    // `all` is the tenant-file watcher's coarse fact: re-read every projection
    // the reader already loaded. A single-kind fact re-reads only its own.
    if (record.kind === "all") this.enqueueAll();
    else this.enqueue(record.kind);
  }

  private enqueue(kind: IdentityProjectionKind): void {
    this.pending.add(kind);
    if (this.flushTimer !== undefined) return;
    this.flushTimer = setTimeout(() => {
      this.flushTimer = undefined;
      void this.flush();
    }, FLUSH_DELAY_MS);
  }

  private enqueueAll(): void {
    for (const kind of KINDS) {
      this.pending.add(kind as IdentityProjectionKind);
    }
    if (this.flushTimer !== undefined) return;
    this.flushTimer = setTimeout(() => {
      this.flushTimer = undefined;
      void this.flush();
    }, FLUSH_DELAY_MS);
  }

  private async flush(): Promise<void> {
    const kinds = new Set(this.pending);
    this.pending.clear();
    if (!kinds.size) return;
    // The session this flush belongs to. A stop (logout, account switch, 401)
    // between any two awaits bumps `session`, and every later step is skipped:
    // a previous account's projections must not be written into the stores the
    // next account reads, and the stores are cleared by the logout itself.
    const session = this.session;
    const live = (): boolean => session === this.session;
    // Permissions first: a revocation changes what the other reads may even ask
    // for, so the UI's `can()` and the stream's own authority settle before the
    // projections are re-read.
    if (kinds.has("permissions")) {
      await store.loadIdentity();
      if (!live()) return;
      if (store.auth() !== "ok") {
        this.stop();
        return;
      }
    }
    // A permissions fact can revoke session.read while a session is open. The
    // permission face is the authority: close the session so its transcript
    // cannot outlive the key (DESIGN work-ia 687-689). This also covers a flush
    // whose kind is not `permissions` but whose settled `can()` is already off.
    if (!can("session.read") && store.activeId() !== null) store.closeSession();
    const safe = async (run: () => Promise<void>): Promise<void> => {
      try {
        await run();
      } catch {
        // A failed re-read is left to the next fact or the page's explicit
        // retry; the stream itself stays connected.
      }
    };
    const pending: Promise<void>[] = [];
    if (live()) {
      pending.push(safe(() => identityAccess.refreshForEvent(kinds)));
      pending.push(safe(() => botAccess.refreshForEvent(kinds)));
      pending.push(safe(() => shares.refreshForEvent(kinds)));
    }
    await Promise.all(pending);
    if (!live()) return;
    if (kinds.has("sessions") && can("session.read") && (store.sessionsLoaded() || store.sessionsReading())) {
      // A coarse `all` fact names no projection. Re-read the session list only
      // when the signed-in reader had loaded it (or is reading it now) and
      // holds the key: an unopened chapter, or a principal the route would 403,
      // stays quiet instead of issuing a read the capability gate rejects. The
      // in-flight case is not dropped: store.refreshSessions queues one
      // trailing read so a change made during the first read is observed.
      await safe(() => store.refreshSessions());
      if (!live()) return;
      await safe(() => workNavigation.refreshForEvent());
      if (!live()) return;
    }
    if (kinds.has("plugins") && store.plugins() !== null) {
      await safe(() => store.loadPlugins());
    }
    if (!live()) return;
    // Losing app.read ends this stream's contract; reconnect would only 403.
    if (!can("app.read")) this.stop();
  }
}

export const identityStream = new IdentityStream();

// The store owns the session; this module owns the connection. Registering the
// sync hook here means a login on /settings or /plugins starts the stream too,
// and a whoami after a permission change stops it when app.read disappears.
store.setIdentityStreamStarter(() => identityStream.sync(store.auth()));

// A transport swap is not a logout: restart the connection on the replacement
// with its queued facts intact and one catch-up on the first open.
store.setIdentityStreamRestarter(() => identityStream.restart());

/** Test alias: the next case starts from idle with no backlog. */
export const resetIdentityStreamForTest = (): void => identityStream.reset();
