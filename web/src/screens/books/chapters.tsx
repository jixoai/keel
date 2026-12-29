// The books chapters — change keel-bot-identity-access, A4.4a/A4.4b; shell IA
// change: the daily rail carries 工作区 / 任务 / 员工 / 团队.
//
// 02 任务 (the super-agent ticket board), 03 员工 and 04 团队 are daily
// chapters; 身份 and 记录 are management faces entered from the settings page,
// and their routes still render here. The router only picks the chapter; each
// chapter gates on its own capability, so a deep link to a page the account
// may not read renders the four-part permission page instead of a blank shell.
import { Text, View } from "nsh";
import { capabilityLabel } from "../../data/permission-catalog";
import { Button, color, lineHeight, space, typeScale,
  column,} from "../../ui/kit";
import { store } from "../../data/store";
import { canAny } from "../../data/permissions";
import { PagePermission, PageUnavailable, touchStyle } from "./common";
import { Paper } from "./shell";
import { IdentityChapter } from "./identity";
import { CreateAccountDialog } from "./accounts";
import { RecordsChapter } from "./records";
import { TeamsChapter } from "./teams";
import { TeamRunPage } from "./run";
import { BoardPage, GonePage } from "../board/page";
import { chromeStateOf, type ChromeFacts } from "../../weights/books/chrome.machine";

/** 04 团队 — the chapter's own capability gate when the chapter component is
 * not mounted (kept for the route router below). */
function TeamsDenied() {
  return <PagePermission capability={capabilityLabel("team_bot.read")} capabilityKey="team_bot.read" />;
}

const chromeFacts = (): ChromeFacts => ({
  route: store.route(),
  section: store.routeSection(),
  runId: store.routeRunId(),
  teamsAllowed: canAny(["team_bot.read", "team_bot.manage"]),
});

/** The route's chapter body (the workspace and the settings/plugin/kit pages are
 * App.tsx's own cases). The one derived state comes from the pure
 * BooksChromeMachine (`chrome.machine.ts`); the screen holds no local flags. */
export function BooksChapterRoute() {
  const state = () => chromeStateOf(chromeFacts());
  return (
    <View testID="books-chapter" style={{ flex: 1, minHeight: 0, flexDirection: "row" }}>
      <If when={state() === "identity"}><IdentityChapter /></If>
      <If when={state() === "records"}><RecordsChapter /></If>
      <If when={state() === "teams-denied"}><TeamsDenied /></If>
      <If when={state() === "teams"}><TeamsChapter /></If>
      <If when={state() === "team-run"}>
        <TeamRunPage teamId={store.routeObjectId() ?? ""} runId={store.routeRunId() ?? ""} />
      </If>
      <If when={state() === "board"}><BoardPage /></If>
      <If when={state() === "gone"}><GonePage /></If>
      <If when={state() === "fallback"}><Fallback /></If>
      {/* The account dialog belongs to the books shell, not one chapter:
          identity creation stays one form. */}
      <CreateAccountDialog />
    </View>
  );
}

function Fallback() {
  return (
    <Paper maxWidth={column.prosePanel}>
      <View style={{ flex: 1, minHeight: 0, alignItems: "center", justifyContent: "center" }}>
        <PageUnavailable
          icon="layers"
          title="这个页面不在当前章节里"
          description="工作、任务与团队是日常章节；员工名单在工作的一级列表；身份与记录是设置页的「管理入口」。"
          action={
            <View style={{ flexDirection: "column", alignItems: "center", gap: space.sm }}>
              <Button label="返回工作区" accessibilityLabel="返回工作区" onPress={() => store.openChapter("workspace")} style={touchStyle()} />
              <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground, textAlign: "center" }}>
                页面地址没有对应到已知章节；你的数据没有被修改。
              </Text>
            </View>
          }
        />
      </View>
    </Paper>
  );
}
