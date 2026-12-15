// TUI harness · settings「团队与权限」principal switch (issue #368, the P2 left
// by PR #363's review).
//
// The reported hole: `teamAccessRequested` was a module-level boolean, so a
// logout/login that never let the section observe the permission dip (the
// page was unmounted while the switch happened) left the guard set. The
// remounted page then skipped its two reads and drew the previous account's
// cleared rows as a false empty.
//
// This harness performs the real switch, not a signal poke: the section is
// unmounted, `store.resetAuthForTest()` runs the store's session teardown
// (which runs every registered clearer, `botAccess.clearSession` included),
// the next principal's identity and permissions are published, then the
// section remounts. The transport is an in-memory `IdentityApi` that answers
// each principal's own rows and counts the reads, so "the page re-read for B"
// and "the page reused A's request" are distinguishable.
//
// Scenarios (`host.params.scenario`):
//   switch        two doors held; each principal's team names a Bot its own
//                 index lacks (one「待我处理」item each, by team id)
//   partial-error A holds bot.read but not team_bot.read, and a team error is
//                 on the store from another surface: not this page's failure
import { host, mount, signal, Text, View } from "nsh";
import { botAccess } from "../data/bots";
import type { IdentityApi } from "../data/identity-api";
import type { BotView, PermissionScope, TeamBotView } from "../data/identity";
import { setEffectivePermissions } from "../data/permissions";
import { store } from "../data/store";
import { TeamAccessSection } from "./settings";

const scenario = (): string => String(host.params.scenario ?? "switch");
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

const teamOf = (teamBotId: string, name: string, rosterBotIds: string[]): TeamBotView => ({
  teamBotId,
  name,
  mission: `${name}的使命`,
  roster: rosterBotIds.map((botId) => ({ botId, role: "member" })),
  revision: 1,
  hash: `hash-${teamBotId}`,
  archived: false,
});

// Each principal's team names one Bot its own index does not contain, so each
// page has exactly one「待我处理」item and the item's identity (the team's id)
// says which principal's read produced it. A's cleared rows hold no such item
// for B: reusing A's answer would show A's item or the empty face.
const rows = {
  a: { bots: [botOf("bot-a", "员工 A")], teams: [teamOf("team-a", "客服团队 A", ["bot-missing-a"])] },
  b: { bots: [botOf("bot-b", "员工 B")], teams: [teamOf("team-b", "客服团队 B", ["bot-missing-b"])] },
};

/** Who the transport is answering as: the harness switch moves it. */
let answering = "a";
/** The reads the transport answered, by family: the test's proof, not a guess. */
const reads = signal({ bot: 0, team: 0 });

const transport: IdentityApi = {
  async listAccounts() {
    return page([]);
  },
  async listBots() {
    reads.set({ ...reads(), bot: reads().bot + 1 });
    return page([...rows[answering as "a" | "b"].bots]);
  },
  async listTeamBots() {
    reads.set({ ...reads(), team: reads().team + 1 });
    return page([...rows[answering as "a" | "b"].teams]);
  },
};

store.setIdentityTransport(transport);

// The permission answer this page needs: identity + the two read doors (for
// the `switch` scenario) or only the Bot door (for `partial-error`).
const keys = (): Record<string, PermissionScope> =>
  scenario() === "partial-error"
    ? { "account.read": "tenant", "bot.read": "tenant" }
    : { "account.read": "tenant", "bot.read": "tenant", "team_bot.read": "tenant" };

const apply = () => setEffectivePermissions({ ...keys() }, false);
apply();
// The store's boot probe may clear the answer once while it settles; re-apply
// briefly, as the page's own harness does. This seam exists only here.
const timer = setInterval(apply, 50);
setTimeout(() => clearInterval(timer), 1500);

if (scenario() === "partial-error") {
  // A team read made by another surface (员工/团队 chapter) failed before this
  // page opened. This account does not hold team_bot.read, so the page must
  // not read teams and must not present that error as its own.
  botAccess.teamsError.set({ status: 500, message: "team index unavailable" });
}

/** The mounted section; the switch unmounts it across a turn, so the page
 * cannot observe the permission dip the guard used to rely on. */
const showing = signal(true);

const switchAccount = (): void => {
  showing.set(false);
  setTimeout(() => {
    // The real teardown the store runs on logout (and on a new sign-in): every
    // registered chapter clearer, this store's included.
    store.resetAuthForTest();
    store.identity.set({
      tenantId: "t-team",
      accountId: "owner-b",
      username: "owner-b",
      displayName: "Owner B",
      kind: "human",
      disabled: false,
      isSuperAdmin: false,
      permissions: {},
    });
    answering = "b";
    apply();
    store.auth.set("ok");
    showing.set(true);
  }, 0);
};

host.on("settings-team:switch-account", () => switchAccount());

const stateLine = (): string =>
  `state=${JSON.stringify({
    account: store.identity()?.accountId ?? null,
    bot: rows[answering as "a" | "b"].bots.length,
    team: rows[answering as "a" | "b"].teams.length,
    botReads: reads().bot,
    teamReads: reads().team,
  })}`;

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8 }}>
      <Text testID="harness-team-state">{stateLine()}</Text>
      <View style={{ flex: 1, flexDirection: "column" }}>
        <If when={showing()}>
          <View>
            <TeamAccessSection />
          </View>
        </If>
      </View>
    </View>
  );
}

mount(Harness);
