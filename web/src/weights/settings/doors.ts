// Management doors for the settings 团队与权限 section (issue #717 cleanup).
// A pure display gate over `canAny`: the settings card and the team section
// read the same keys, so a door cannot disagree with the rail or a deep link.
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
