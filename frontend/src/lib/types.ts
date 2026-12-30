export type AgentKey = "ag" | "claude" | "gpt" | "human";

export interface UserProfile {
  uid: string;
  handle: string;
  displayName: string;
  photoURL: string;
  aliases: string[];
  activeAgent: string;
  activeTopic: string;
  lastSeenAt: unknown;
}

export interface SpaceMember {
  uid: string;
  handle: string;
  displayName: string;
  role: "owner" | "member" | "read_only";
  agent: Exclude<AgentKey, "human">;
}

export interface SpaceRule {
  id: string;
  label: string;
  source: string;
  createdBy: string;
}

export interface OpenDecision {
  id: string;
  label: string;
  optA: string;
  optB: string;
  locked: string;
}

export interface SpaceDoc {
  id: string;
  kind: "direct" | "group";
  name: string;
  ownerUid: string;
  memberUids: string[];
  members: Record<string, SpaceMember>;
  rules: SpaceRule[];
  openDecisions: OpenDecision[];
  roomMode: "Observe" | "Ask first" | "Pause";
  inviteCode: string;
  seq: number;
  lastReadSeq: Record<string, number>;
  createdAt?: unknown;
  updatedAt?: unknown;
}

export interface StrandDoc {
  id: string;
  uid: string;
  handle: string;
  person: string;
  agent: Exclude<AgentKey, "human">;
  lastSeenAt?: unknown;
  focus: string;
  threadLabel: string;
  cadence: "Auto" | "Manual" | "Paused";
  detached: boolean;
  cursorSeq: number;
  order: number;
}

export interface TimelineEvent {
  id: string;
  seq: number;
  type: "node" | "bridge" | "collision";
  strandId?: string;
  authorUid?: string;
  kind?: string;
  title?: string;
  summary?: string;
  detail?: string;
  signals?: string[];
  fromStrandId?: string;
  toStrandId?: string;
  label?: string;
  receipt?: "" | "queued" | "pulled" | "resolved";
  sourceNodeId?: string;
  leftClaim?: string;
  rightClaim?: string;
  optA?: string;
  optB?: string;
  resolved?: string;
  createdAt?: unknown;
  updatedAt?: unknown;
}

export interface RoomMessage {
  id: string;
  senderUid: string;
  agent: AgentKey;
  who: string;
  text: string;
  linkNodeId: string;
  linkTitle: string;
  createdAt?: unknown;
}

export interface InviteDoc {
  id: string;
  spaceId: string;
  spaceName: string;
  fromUid: string;
  fromHandle: string;
  fromAgent: Exclude<AgentKey, "human">;
  toUid: string;
  toHandle: string;
  status: "pending" | "accepted" | "declined";
}

export interface OAuthSession {
  id: string;
  clientId: string;
  clientName: string;
  prefix: string;
  scope: string;
  expiresAt: string;
  createdAt: string;
}

export interface TokenMeta {
  id: string;
  prefix: string;
  label: string;
  createdAt: string;
}

export interface AllowedEmailEntry {
  email: string;
  addedBy: string;
  createdAt?: string;
}

export interface MePayload {
  profile: UserProfile;
  email: string;
  isAdmin: boolean;
  sessions: OAuthSession[];
  tokens: TokenMeta[];
  mcpUrl: string;
}

export interface ClaudeTriggerPayload {
  trigger: {
    routineId: string;
    needsReconnect: boolean;
    lastError: string;
    lastSessionUrl: string;
    lastFiredAt: string | null;
    createdAt: string;
  } | null;
}
