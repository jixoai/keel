// TUI harness · settings「检查点」 states (issue #145 review P2): the section's
// own permission/empty/loading/error faces with the permission answer scripted
// before mount. Success is the App fixture test. The store probe may clear
// permissions once while it settles, so the scripted answer is re-applied
// briefly; this seam exists only in the harness.
import { host, mount, View } from "nsh";
import { setEffectivePermissions } from "../data/permissions";
import { store } from "../data/store";
import { CheckpointsSection } from "./settings-checkpoints";

const scenario = (): string => String(host.params.scenario ?? "empty");
const answer: Record<string, "tenant"> =
  scenario() === "permission" ? {} : { "session.read": "tenant" };
const apply = () => setEffectivePermissions({ ...answer }, false);
apply();
const timer = setInterval(apply, 50);
setTimeout(() => clearInterval(timer), 1500);
if (scenario() === "empty") {
  store.sessions.set([]);
} else if (scenario() === "loading") {
  store.sessions.set([{ sessionId: "s-checkpoint", title: "检查点会话" }]);
  store.checkpointPolicyLoading.set(true);
} else if (scenario() === "error") {
  store.sessions.set([{ sessionId: "s-checkpoint", title: "检查点会话" }]);
  store.checkpointPolicyError.set("checkpoint policy unavailable");
  store.checkpointPolicyErrorStatus.set(500);
}

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8 }}>
      <CheckpointsSection />
    </View>
  );
}

mount(Harness);
