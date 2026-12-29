// Session freeze affordances (change keel-session-freeze).
//
// One module owns the freeze/unfreeze dialog, the frozen read-only banner and
// the owner/permission gate. The server remains authoritative; `can()` only
// decides whether to offer the action, and the owner relation is required
// because session.freeze is owner-bound.
import { Text, View } from "nsh";
import {
  sessionFreezeBusy,
  sessionFreezeError,
  sessionFreezeReason,
  sessionFreezeRequest,
} from "./runtime";
import type { QueueItemView, SessionFreezeState, SessionSummary } from "../../data/contract";
import { can } from "../../data/permissions";
import { store } from "../../data/store";
import {
  Badge,
  Button,
  Card,
  CardContent,
  Dialog,
  Input,
  space,
  typeScale,
  color,
  weight,
} from "../../ui/kit";
import { sessionTitle } from "../../ui/session-title";

// The dialog's view values live in the domain runtime seam (`runtime.ts`), so
// this module owns the one request/reason/error/busy record shared with the
// root `FreezeDialog` (App.tsx imports the same module through the screen
// shim `screens/session-freeze.tsx`). No local signal is declared here.
const freezeRequest = sessionFreezeRequest;
const freezeReason = sessionFreezeReason;
const freezeError = sessionFreezeError;
const freezeBusy = sessionFreezeBusy;

/** The action is offered only to an owner-relation account that holds the
 * high-risk session.freeze key. The server still checks both. */
export function canFreezeSession(row: SessionSummary): boolean {
  const me = store.identity()?.accountId;
  if (!me || row.ownerAccountId !== me) return false;
  return can("session.freeze", { relation: "owner" });
}

export function openSessionFreeze(row: SessionSummary): void {
  freezeReason.set("");
  freezeError.set(null);
  freezeBusy.set(false);
  freezeRequest.set({
    sessionId: row.sessionId,
    title: sessionTitle(row),
    frozen: row.frozen === true,
  });
}

/** Open the dialog for the active frozen session (the lock banner's action). */
export function openActiveSessionFreeze(): void {
  const id = store.activeId();
  if (!id) return;
  const row = store.sessions().find((candidate) => candidate.sessionId === id);
  freezeReason.set("");
  freezeError.set(null);
  freezeBusy.set(false);
  freezeRequest.set({
    sessionId: id,
    title: row ? sessionTitle(row) : "当前会话",
    frozen: true,
  });
}

function closeFreezeDialog(): void {
  if (freezeBusy()) return;
  freezeRequest.set(null);
}

async function submitFreeze(): Promise<void> {
  const request = freezeRequest();
  if (!request) return;
  const reason = freezeReason().trim();
  if (!reason) {
    freezeError.set("请填写原因。");
    return;
  }
  freezeBusy.set(true);
  freezeError.set(null);
  try {
    if (request.frozen) await store.unfreezeSession(request.sessionId, reason);
    else await store.freezeSession(request.sessionId, reason);
    freezeRequest.set(null);
  } catch (error) {
    // Lower-authority unfreeze is an action-level failure: keep the dialog and
    // the readable frozen transcript behind it, and show the server's reason.
    freezeError.set(error instanceof Error ? error.message : String(error));
  } finally {
    freezeBusy.set(false);
  }
}

/** The frozen actor, with a stable fallback while the list refresh resolves a
 * display name. A lock must always name who applied it and why. */
export function freezeActor(state: SessionFreezeState): string {
  if (state.frozenByDisplayName) return state.frozenByDisplayName;
  if (state.frozenByAccountId) return `账号 ${state.frozenByAccountId}`;
  return "未知账号";
}

/** The read-only lock shown where the composer would be. The transcript stays
 * mounted and scrollable above it. */
export function FrozenBanner(props: { state: SessionFreezeState; onUnfreeze?: () => void }) {
  const actor = () => freezeActor(props.state);
  const reason = () => props.state.freezeReason?.trim() || "未填写原因";
  return (
    <Card testID="session-frozen-banner" accessibilityLabel={`会话已冻结，${actor()}，${reason()}`}>
      <CardContent>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <Badge variant="warning" icon="lock" label="只读" />
          <View style={{ flexDirection: "column", flex: 1, minWidth: 0, gap: space.xxs }}>
            <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
              会话已冻结
            </Text>
            <Text
              testID="session-frozen-detail"
              style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 2 }}
            >
              {`${actor()} · ${reason()}`}
            </Text>
          </View>
          <If when={!!props.onUnfreeze}>
            <Button
              testID="session-unfreeze"
              variant="outline"
              size="sm"
              icon="lock"
              label="解除冻结"
              onPress={() => props.onUnfreeze?.()}
            />
          </If>
        </View>
      </CardContent>
    </Card>
  );
}

/** Pending cards remain visible while frozen, but carry no edit/withdraw
 * action: the lock is a read-only projection of the same server queue. */
export function FrozenQueue(props: { items: QueueItemView[] }) {
  const items = () => props.items.filter((item) => item.delivery !== "guide");
  return (
    <If when={items().length > 0}>
      <Card testID="frozen-queue" accessibilityLabel="冻结会话的待发送卡片">
        <CardContent>
          <View style={{ flexDirection: "column", gap: space.sm }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              待发送卡片（只读）
            </Text>
            {items().map((item) => (
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                <Text style={{ flex: 1, numberOfLines: 1, fontSize: typeScale.sm, color: color.foreground }}>
                  {item.text}
                </Text>
                <Badge variant="secondary" label="只读" />
              </View>
            ))}
          </View>
        </CardContent>
      </Card>
    </If>
  );
}

/** The one freeze/unfreeze dialog, mounted at the app root. */
export function FreezeDialog() {
  const current = () => freezeRequest();
  return (
    <Dialog
      testID="session-freeze-dialog"
      open={current() !== null}
      title={current()?.frozen ? "解除冻结会话" : "冻结会话"}
      description={
        current()?.frozen
          ? "解除后，会话恢复写入；待发送卡片和审批保持原样。"
          : "冻结后，会话保留历史并保持可见，但所有写入都会被拒绝。"
      }
      onOpenChange={(open) => {
        if (!open) closeFreezeDialog();
      }}
      footer={
        <>
          <Button
            testID="session-freeze-cancel"
            variant="outline"
            label="取消"
            disabled={freezeBusy()}
            onPress={closeFreezeDialog}
          />
          <Button
            testID="session-freeze-confirm"
            label={current()?.frozen ? "解除冻结" : "冻结"}
            loading={freezeBusy()}
            disabled={freezeBusy()}
            onPress={() => void submitFreeze()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.sm }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {current()?.title ?? ""}
        </Text>
        <Input
          testID="session-freeze-reason"
          value={freezeReason()}
          onChange={(value) => freezeReason.set(value)}
          placeholder="原因（必填）"
          accessibilityLabel="冻结原因"
          size="field"
        />
        <If when={freezeError() !== null}>
          <Text testID="session-freeze-error" style={{ fontSize: typeScale.sm, color: color.danger }}>
            {freezeError() ?? ""}
          </Text>
        </If>
      </View>
    </Dialog>
  );
}