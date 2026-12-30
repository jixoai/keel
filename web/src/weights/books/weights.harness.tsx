// TUI harness for the Books/chrome Weights (issue #717, Keel-Weight).
// Mounts the real production Weight components in the machine state named by
// `host.params.weight` / `host.params.state`, against real store signals so
// the rendered face is the machine state rather than a look-alike.
import { effect, host, mount, signal, Text, View } from "nsh";
import { restoreAppearance } from "../../ui/appearance";
import { color, space } from "../../ui/kit";
import { store } from "../../data/store";
import { NativeAdminGateWeight } from "./native-admin-gate";
import { ConnectionNoticeWeight } from "./connection-notice";
import { ConfirmDialogWeight } from "./confirm-dialog";
import { LiveBadgeWeight } from "./live-badge-weight";

void restoreAppearance();
store.skipBootForTest();

function Body(props: { weight: string; state: string }) {
  const weight = () => props.weight;
  const state = () => props.state;
  if (weight() === "native-admin-gate") {
    effect(() => {
      if (state() === "native-checking") {
        store.mode.set("checking");
        store.auth.set("unknown");
      } else if (state() === "native-offline") {
        store.mode.set("offline");
        store.auth.set("unknown");
        store.sessionsError.set("无法连接本机 Keel 服务（测试夹具）");
      } else {
        store.mode.set("http");
        store.auth.set("required");
        store.authError.set("本机管理员入口不可用（测试夹具）");
      }
    });
    return <NativeAdminGateWeight />;
  }
  if (weight() === "connection-notice") {
    store.route.set("workspace");
    store.activeId.set("weights-session");
    effect(() => {
      const status = state() === "connecting" ? "connecting" : state() === "reconnecting" ? "reconnecting" : state() === "closed" ? "closed" : state() === "hidden" ? "open" : "closed";
      store.connection.set({ status: status as never, lastSeq: 0 });
    });
    return <ConnectionNoticeWeight />;
  }
  if (weight() === "live-badge") {
    // The badge derives from the transport facts; the harness sets the store's
    // mode/connection the same way a live connection would.
    effect(() => {
      if (state() === "offline") {
        store.mode.set("offline");
        store.connection.set({ status: "open", lastSeq: 0 });
      } else if (state() === "degraded") {
        store.mode.set("http");
        store.connection.set({ status: "connecting", lastSeq: 0 });
      } else {
        store.mode.set("http");
        store.connection.set({ status: "open", lastSeq: 0 });
      }
    });
    return <LiveBadgeWeight labels={{ live: "实时", degraded: "重连中", offline: "离线" }} />;
  }
  if (weight() === "confirm-dialog") {
    // The harness owns the question store a real screen would: confirming (or
    // cancelling) clears it, so the Weight's open prop drops like production.
    const asked = signal(state() !== "closed" && state() !== "gone");
    return (
      <ConfirmDialogWeight
        testID="weights-confirm-dialog"
        open={asked()}
        busy={state() === "busy"}
        failed={state() === "failed"}
        title="删除会话？"
        description="「验收会话」及其消息将被删除，此操作不可撤销。"
        confirmLabel="删除"
        cancelLabel="取消"
        destructive
        onConfirm={() => asked.set(false)}
        onCancel={() => asked.set(false)}
      />
    );
  }
  return <Text testID="weights-unknown">unknown weight</Text>;
}

function Harness() {
  return (
    <View testID="weights-harness" style={{ flex: 1, backgroundColor: color.background, padding: space.md }}>
      <Body weight={String(host.params.weight ?? "native-admin-gate")} state={String(host.params.state ?? "native-checking")} />
    </View>
  );
}

mount(Harness);
