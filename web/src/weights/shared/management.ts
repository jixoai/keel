// Shared Weight management doors (issue #717 cleanup lane): one pure display
// table over `canAny` for the management entries the settings page and the
// daily navigation both gate. Lives under `weights/` so a Weight reads the
// same vocabulary without importing a screen module; the server remains the
// authority for every request.
import { canAny } from "../../data/permissions";

export type ManagementDoor = "identity" | "records" | "bots" | "teams";

export const MANAGEMENT_KEYS: Record<ManagementDoor, string[]> = {
  identity: ["account.read", "permission.read"],
  records: ["audit.read"],
  bots: ["bot.read", "bot.manage"],
  teams: ["team_bot.read", "team_bot.manage"],
};

export function managementDoors(): Record<ManagementDoor, boolean> {
  return {
    identity: canAny(MANAGEMENT_KEYS.identity),
    records: canAny(MANAGEMENT_KEYS.records),
    bots: canAny(MANAGEMENT_KEYS.bots),
    teams: canAny(MANAGEMENT_KEYS.teams),
  };
}
