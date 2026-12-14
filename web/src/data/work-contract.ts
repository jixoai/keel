// #228 Phase 3 · 2026-12-14：工作导航只投影会话；成员与账号置顶各自独立。
import type { BotAvatar } from "./identity";

export interface WorkBot {
  id: string;
  name: string;
  title: string;
  accountId?: string;
  avatar?: BotAvatar;
}

/** Logo 是后端保存的原始复合配置；缺项使用主题令牌，不臆造图片。 */
export interface ProjectLogoConfig {
  text?: string;
  fontSize?: number;
  pattern?: "none" | "lines" | "dots";
  gradientStart?: string;
  gradientEnd?: string;
  gradientAngle?: number;
  shape?: "rounded" | "circle" | "square";
}

export interface ProjectChip {
  projectId: string;
  name: string;
  logo: ProjectLogoConfig;
  archived?: boolean;
}

export interface WorkProject extends ProjectChip {
  description: string;
  createdAt: string;
  updatedAt: string;
  archivedAt?: string;
}

export interface ProjectMember {
  botId: string;
  bot?: WorkBot;
}

export interface ProjectDetail {
  project: WorkProject;
  members: ProjectMember[];
  sessionIds: string[];
}

export interface SessionPin {
  sessionId: string;
  pinnedAt: string;
  sortKey: number;
  sortVersion: number;
}

export interface PinSnapshot {
  pins: SessionPin[];
  sortVersion: number;
}

export interface CreateProjectInput {
  name: string;
  description: string;
  logo: ProjectLogoConfig;
  memberBotIds: string[];
  sessionId?: string;
}

/** 现有 HTTP 契约。Sandbox 授权组尚未接入，不在此伪造字段。 */
export interface WorkApi {
  listProjects(): Promise<WorkProject[]>;
  getProjectDetail(id: string): Promise<ProjectDetail>;
  createProject(input: CreateProjectInput): Promise<WorkProject>;
  addProjectMember(projectId: string, botId: string): Promise<void>;
  removeProjectMember(projectId: string, botId: string): Promise<void>;
  listSessionPins(): Promise<PinSnapshot>;
  pinSession(id: string): Promise<void>;
  unpinSession(id: string): Promise<void>;
  reorderSessionPins(ids: string[], sortVersion: number): Promise<PinSnapshot>;
}

export const workRecord = (value: unknown): Record<string, unknown> =>
  value !== null && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : {};
const text = (value: unknown): string => typeof value === "string" ? value : "";
const array = (value: unknown): unknown[] => Array.isArray(value) ? value : [];

export function parseWorkBot(value: unknown): WorkBot | undefined {
  const row = workRecord(value);
  if (!text(row.id)) return undefined;
  const avatar = workRecord(row.avatar);
  const mark: BotAvatar | undefined = avatar.kind === "text" && typeof avatar.text === "string"
    ? { kind: "text", text: avatar.text, ...(typeof avatar.preset === "number" ? { preset: avatar.preset } : {}) }
    : avatar.kind === "image" && typeof avatar.fileId === "string" ? { kind: "image", fileId: avatar.fileId }
    : avatar.kind === "mascot" ? { kind: "mascot" } : undefined;
  return { id: text(row.id), name: text(row.name), title: text(row.title), accountId: text(row.accountId) || undefined, avatar: mark };
}

export function parseProjectLogoConfig(value: unknown): ProjectLogoConfig {
  const logo = workRecord(value);
  const pattern = logo.pattern === "lines" || logo.pattern === "dots" ? logo.pattern : "none";
  const shape = logo.shape === "circle" || logo.shape === "square" ? logo.shape : "rounded";
  const color = (value: unknown): string | undefined => typeof value === "string" && /^#[0-9a-fA-F]{3}(?:[0-9a-fA-F]{3})?$/.test(value) ? value : undefined;
  const fontSize = typeof logo.fontSize === "number" && Number.isFinite(logo.fontSize) ? Math.max(8, Math.min(48, logo.fontSize)) : undefined;
  const gradientAngle = typeof logo.gradientAngle === "number" && Number.isFinite(logo.gradientAngle) ? Math.max(0, Math.min(360, logo.gradientAngle)) : undefined;
  return {
    text: text(logo.text).slice(0, 32),
    fontSize,
    pattern,
    gradientStart: color(logo.gradientStart),
    gradientEnd: color(logo.gradientEnd),
    gradientAngle,
    shape,
  };
}
export function parseProjectChip(value: unknown): ProjectChip {
  const row = workRecord(value);
  return { projectId: text(row.projectId), name: text(row.name), logo: parseProjectLogoConfig(row.logo), archived: row.archived === true };
}

export function parseWorkProject(value: unknown): WorkProject {
  const row = workRecord(value);
  return { ...parseProjectChip(row), description: text(row.description), createdAt: text(row.createdAt), updatedAt: text(row.updatedAt), archivedAt: text(row.archivedAt) || undefined };
}

export function parseProjectDetail(value: unknown): ProjectDetail {
  const row = workRecord(value);
  return {
    project: parseWorkProject(row.project),
    members: array(row.members).map((value) => { const member = workRecord(value); return { botId: text(member.botId), bot: parseWorkBot(member.bot) }; }).filter((member) => !!member.botId),
    sessionIds: array(row.sessions).map((value) => text(workRecord(value).sessionId)).filter(Boolean),
  };
}
export function parsePinSnapshot(value: unknown): PinSnapshot {
  const row = workRecord(value);
  return {
    sortVersion: typeof row.sortVersion === "number" ? row.sortVersion : 0,
    pins: array(row.pins).map((value): SessionPin => {
      const pin = workRecord(value);
      return { sessionId: text(pin.sessionId), pinnedAt: text(pin.pinnedAt), sortKey: typeof pin.sortKey === "number" ? pin.sortKey : 0, sortVersion: typeof pin.sortVersion === "number" ? pin.sortVersion : 0 };
    }).filter((pin) => !!pin.sessionId).sort((a, b) => b.sortKey - a.sortKey || b.pinnedAt.localeCompare(a.pinnedAt)),
  };
}
