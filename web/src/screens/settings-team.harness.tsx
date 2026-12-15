// TUI harness · settings「团队与权限」five states (issue #145 review P1).
//
// The real TeamAccessSection, with the permission answer and the two data
// failures scripted: loading (permissions not read), permission (read but none
// of the four management keys), error (identity door present, the Bot/team
// read failed). Success is exercised by the shell's books fixture. The store's
// boot probe may clear permissions once while it settles, so the scripted
// answer is re-applied briefly; this seam exists only in the harness.
import { host, mount, View } from "nsh";
import { resetPermissions, setEffectivePermissions } from "../data/permissions";
import { botAccess } from "../data/bots";
import { TeamAccessSection } from "./settings";

const scenario = (): string => String(host.params.scenario ?? "permission");

if (scenario() === "loading") {
  resetPermissions();
} else {
  const permission: Record<string, "tenant"> =
    scenario() === "permission"
      ? { "session.read": "tenant" }
      : { "account.read": "tenant" };
  const apply = () => setEffectivePermissions({ ...permission }, false);
  apply();
  const timer = setInterval(apply, 50);
  setTimeout(() => clearInterval(timer), 1500);
  if (scenario() === "error") {
    botAccess.botsError.set({ status: 500, message: "bot index unavailable" });
  }
  if (scenario() === "empty") {
    // The page's empty state is the success body with no pending items.
    botAccess.bots.set([]);
    botAccess.teams.set([]);
  }
}

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8 }}>
      <TeamAccessSection />
    </View>
  );
}

mount(Harness);
