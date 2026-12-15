// TUI harness · settings「团队与权限」five states (issue #145 review P1; read
// guards fixed in issue #368).
//
// The real TeamAccessSection, with the permission answer and the two data
// reads scripted: loading (permissions not read), permission (read but none of
// the four management keys), error (the Bot door held and its read failing),
// empty (the two doors held, both reads landing with no pending item). Success
// with rows is the shell's books fixture and the principal-switch harness.
//
// The two read scenarios hold the keys whose reads they exercise: the page
// reads only the doors this account holds, so a scenario that holds neither
// Bot nor team key has no Bot/team read to fail and cannot be the error face
// (issue #368: the page used to report a Bot-index error it never requested).
// The store's boot probe may clear permissions once while it settles, so the
// scripted answer is re-applied briefly; this seam exists only in the harness.
import { host, mount, View } from "nsh";
import { resetPermissions, setEffectivePermissions } from "../data/permissions";
import { botAccess } from "../data/bots";
import type { IdentityApi } from "../data/identity-api";
import type { BotView, TeamBotView } from "../data/identity";
import { store } from "../data/store";
import { TeamAccessSection } from "./settings";

const scenario = (): string => String(host.params.scenario ?? "permission");

const page = <T,>(items: T[]) => ({ items, limit: 100, hasMore: false });

const botOf = (botId: string, name: string): BotView => ({
  botId,
  name,
  profileId: `profile-${botId}`,
  modelKind: "text",
  defaultModel: { providerId: "s2api", modelId: "deepseek-v4.1-flash" },
  harness: { tools: [], context: { instruction: "", permissions: [] } },
  archived: false,
});

const teamOf = (teamBotId: string, name: string): TeamBotView => ({
  teamBotId,
  name,
  mission: `${name}的使命`,
  roster: [],
  revision: 1,
  hash: `hash-${teamBotId}`,
  archived: false,
});

if (scenario() === "loading") {
  resetPermissions();
} else {
  const permission: Record<string, "tenant"> =
    scenario() === "permission"
      ? { "session.read": "tenant" }
      : scenario() === "error"
        ? { "account.read": "tenant", "bot.read": "tenant" }
        : { "bot.read": "tenant", "team_bot.read": "tenant" };
  const apply = () => setEffectivePermissions({ ...permission }, false);
  apply();
  const timer = setInterval(apply, 50);
  setTimeout(() => clearInterval(timer), 1500);
}

if (scenario() === "error" || scenario() === "empty") {
  // An in-memory identity transport: the error scenario's Bot read fails, the
  // empty scenario's two reads answer empty pages. Nothing else is scripted.
  const transport: IdentityApi = {
    async listAccounts() {
      return page([]);
    },
    async listBots() {
      if (scenario() === "error") throw new Error("bot index unavailable");
      return page([botOf("bot-seat", "员工一号")]);
    },
    async listTeamBots() {
      return page(scenario() === "empty" ? [] : [teamOf("team-empty", "客服团队")]);
    },
  };
  store.setIdentityTransport(transport);
}

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8 }}>
      <TeamAccessSection />
    </View>
  );
}

mount(Harness);
