// The board's permission face: PagePermission with the board namespace's
// labels. Not a Weight of its own (no machine face): a shared atom wrapper the
// board Weights compose (the Weight boundary is `board.page` / `board.sync` /
// `board.automation`, which own the permission states). Every board surface
// goes through this wrapper so an English board never falls back to a Chinese
// permission page.
import { t } from "nsh/i18n";
import { PagePermission } from "./atoms";
import { store } from "../../data/store";
import { boardViewMobile, boardViewWorkspace } from "../../embed/board-runtime";

export function BoardPermission(props: { capability: string; capabilityKey: string; testID?: string }) {
  const account = () => store.identity()?.displayName || store.identity()?.username || t("board.permission.accountFallback");
  return (
    <PagePermission
      capability={props.capability}
      capabilityKey={props.capabilityKey}
      testID={props.testID}
      accountName={account()}
      buttonSize="field"
      mobile={boardViewMobile()}
      onBack={() => boardViewWorkspace()}
      title={t("board.permission.title")}
      description={t("board.permission.description", { capability: props.capability, account: account() })}
      request={t("board.permission.request", {
        capability: props.capability,
        key: props.capabilityKey,
        account: account(),
      })}
      backLabel={t("board.permission.back")}
      copyLabel={t("board.permission.copy")}
      technicalDetail={t("board.permission.technical", { key: props.capabilityKey })}
    />
  );
}
