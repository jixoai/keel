// TUI harness · settings「团队与权限」principal switch, grant change and shared
// store errors (issue #368; the P1/P2 round from PR #379's review).
//
// The reported holes:
//   - the read guard was a module-level boolean that survived a teardown, so a
//     logout/login skipped both reads for the new account and drew the
//     previous account's cleared rows as a false empty;
//   - the same guard marked the new principal from a *mounted* page: the
//     teardown bumps the Bot store's generation synchronously while the ending
//     account's permission answer was still loaded, so the next sign-in with
//     the same doors matched the old mark and read nothing;
//   - the key ignored which doors were held, so a same-session whoami that
//     granted team_bot.read never read teams;
//   - the error face read the shared stores, so another surface's failure on a
//     held door became this page's.
//
// This harness runs the real store teardown (`resetAuthForTest` runs every
// registered clearer) and counts the transport's reads, so "the page re-read
// for B" is a counted fact, not an inference from a rendering.
//
// Scenarios (`host.params.scenario`):
//   switch          A → B with the section unmounted across the switch (the
//                   guard must not survive an unobserved teardown)
//   mounted-switch  A → B with the section mounted: the teardown wakes the
//                   page's synchronous effect, which must request nothing
//                   while the permission answer is unloaded
//   grant-change    bot.read held, then a same-session whoami adds
//                   team_bot.read: the newly held door reads teams
//   partial-error   A holds bot.read but not team_bot.read, and a team error
//                   is on the store from another surface: not this page's
//                   failure
//   foreign-error   this page's bot read lands, then another surface's bot
//                   read fails on the shared store: not this page's failure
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
/** The `foreign-error` case flips this after the page's own read landed. */
let foreignBotFailure = false;

const transport: IdentityApi = {
  async listAccounts() {
    return page([]);
  },
  async listBots() {
    reads.set({ ...reads(), bot: reads().bot + 1 });
    if (foreignBotFailure) throw new Error("foreign bot read failed");
    return page([...rows[answering as "a" | "b"].bots]);
  },
  async listTeamBots() {
    reads.set({ ...reads(), team: reads().team + 1 });
    return page([...rows[answering as "a" | "b"].teams]);
  },
};

store.setIdentityTransport(transport);

/** Whether the `grant-change` scenario has added team_bot.read yet. */
let granted = false;

// The permission answer this page needs: the same two read doors for the two
// switch scenarios, only the Bot door until the grant in `grant-change`, and
// only the Bot door in the two error scenarios.
const keys = (): Record<string, PermissionScope> => {
  if (scenario() === "partial-error" || scenario() === "foreign-error") {
    return { "account.read": "tenant", "bot.read": "tenant" };
  }
  if (scenario() === "grant-change" && !granted) {
    return { "account.read": "tenant", "bot.read": "tenant" };
  }
  return { "account.read": "tenant", "bot.read": "tenant", "team_bot.read": "tenant" };
};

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

/** The mounted section; the plain switch unmounts it across a turn, so the
 * page cannot observe the permission dip the old guard relied on. The
 * `mounted-switch` case keeps it mounted to hit the synchronous wake-up. */
const showing = signal(true);

const signInB = (): void => {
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
};

const switchAccount = (): void => {
  showing.set(false);
  setTimeout(() => {
    // The real teardown the store runs on logout (and on a new sign-in): every
    // registered chapter clearer, this store's included.
    store.resetAuthForTest();
    signInB();
    showing.set(true);
  }, 0);
};

/** The same real teardown with the page still mounted: `resetAuthForTest`
 * clears the permission answer before the clearers run, and a clearer bumps
 * the Bot store's generation synchronously inside it. */
const switchAccountMounted = (): void => {
  store.resetAuthForTest();
  signInB();
};

host.on("settings-team:switch-account", () => switchAccount());
host.on("settings-team:switch-account-mounted", () => switchAccountMounted());

if (scenario() === "grant-change") {
  // A same-session whoami that grants the team door: the page must read teams
  // for the door it just gained.
  host.on("settings-team:grant-team", () => {
    granted = true;
    apply();
  });
}

if (scenario() === "foreign-error") {
  // Another surface (员工/团队 chapter) re-reads the shared Bot index and
  // fails after this page's own read succeeded.
  host.on("settings-team:foreign-bot-error", () => {
    foreignBotFailure = true;
    void botAccess.loadBots();
  });
}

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
      <If when={!!botAccess.botsError()}>
        <Text testID="harness-store-bot-error">{botAccess.botsError()?.message ?? ""}</Text>
      </If>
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
