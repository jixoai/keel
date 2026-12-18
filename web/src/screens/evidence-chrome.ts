// Harness-only chrome seed (change keel-ui-overhaul-slice5): the five-state
// screenshots must show the same system bar as the real App, including the
// four pending approvals badge. The scenario harnesses do not boot sessions,
// so they seed the one fact the badge reads. Not part of a product launch.
import type { SessionSummary } from "../data/contract";
import { store } from "../data/store";

export function seedEvidenceChrome(): void {
  if (store.sessions().length > 0) return;
  const rows: SessionSummary[] = [1, 2, 3, 4].map((index) => ({
    sessionId: `evidence-pending-${index}`,
    pendingDecision: true,
  }));
  store.sessions.set(rows);
  store.sessionsLoading.set(false);
  store.sessionsLoaded.set(true);
}
