import type { HelperAccess, HelperAccessDraft, HelperTask } from '../domain/helper'
import type { AccountEntry, FamilyRegistration } from '../domain/registration'
import type { LearningProfile, LearningPolicy, FamilySubscription } from '../domain/subscription'
import type { ReadingMode } from '../domain/reading'
import type { LoginOptions, TrustedDevice } from '../domain/devices'
import type { MathSettings, MathView, ActivityReward } from '../domain/learning'
import type { FamilyOverview, FamilyAction, FamilyDraft, FamilyEntry, FamilyKind } from '../domain/family'
import type { Assignment, BehaviorRating, Chore, ChoreDraft, LeaderboardEntry, LoginResponse, Participant, Reward, RewardPeriod, RewardType, Task } from '../domain/models'

export type ParticipantDraft = { name: string; role: Participant['role']; pin: string }
export type RewardDraft = { title: string; description: string; period: RewardPeriod; rewardType: RewardType; starCost: number; smileCost: number; participantIds: number[] }
export interface FamilyQuestGateway {
 helperAccess(): Promise<HelperAccess[]>
 createHelperAccess(input: HelperAccessDraft): Promise<{access: HelperAccess; token: string}>
 revokeHelperAccess(id: number): Promise<void>
 helperTasks(token: string, signal: AbortSignal): Promise<HelperTask[]>
 mcpGrants(): Promise<import('../domain/mcp').MCPGrant[]>
 createMCPGrant(input: import('../domain/mcp').MCPGrantInput, proof: string): Promise<{grant: import('../domain/mcp').MCPGrant; token: string}>
 revokeMCPGrant(id: string): Promise<unknown>
 version(): Promise<import('../domain/version').DeploymentInfo>
 config(): Promise<{saas: boolean; sso?: boolean; loginUrl?: string}>
 ssoSession(): Promise<AccountEntry>
 restoreAccount(): Promise<AccountEntry | null>
 registerFamily(input: FamilyRegistration): Promise<Participant[]>
 selectAccountProfile(participantId:number,pin:string): Promise<LoginResponse>
 accountLogin(email: string, password: string): Promise<LoginResponse>
 renameFamily(name: string): Promise<{name: string}>
 subscription(): Promise<FamilySubscription>
 learningPolicy(): Promise<LearningPolicy>
 learningProfile(id: number): Promise<LearningProfile>
 saveLearningProfile(id: number, profile: LearningProfile): Promise<unknown>
 startReading(id: string, level: ReadingMode): Promise<unknown>
 completeReading(id: string, level: ReadingMode): Promise<ActivityReward>
 finishMath(id: string): Promise<MathView>
 mathSessions(): Promise<MathView[]>
 startMath(settings: MathSettings): Promise<MathView>
 answerMath(id: string, index: number, values: Record<string, number>): Promise<MathView>
 activityRewards(): Promise<ActivityReward[]>

 familyOverview(date: string): Promise<FamilyOverview>
 familyEntries(): Promise<FamilyEntry[]>
 createFamily(kind: FamilyKind, draft: FamilyDraft): Promise<FamilyEntry>
 editFamily(id: number, version: number, draft: FamilyDraft): Promise<FamilyEntry>
 familyAction(id: number, version: number, action: FamilyAction): Promise<FamilyEntry>
 participants(): Promise<Participant[]>
 chores(): Promise<Chore[]>
 assignments(): Promise<Assignment[]>
 rewards(): Promise<Reward[]>
 tasks(date: string): Promise<Task[]>
 leaderboard(period: RewardPeriod, date: string): Promise<LeaderboardEntry[]>
 ratings(date: string): Promise<BehaviorRating[]>
 restoreSession(): Promise<LoginResponse | null>
 logout(): Promise<unknown>
 confirmParent(pin: string): Promise<{proof: string}>
 devices(): Promise<TrustedDevice[]>
 revokeDevice(id: string, proof: string): Promise<unknown>
 login(id: number, pin: string, options?: LoginOptions): Promise<LoginResponse>
 saveChore(id: number | 'new', draft: ChoreDraft): Promise<unknown>
 completeTask(id: number): Promise<unknown>
 confirmTask(id: number, rating: number): Promise<unknown>
 rateBehavior(date: string, target: number, rating: number): Promise<BehaviorRating>
 createParticipant(input: ParticipantDraft): Promise<Participant>
 deleteParticipant(id: number): Promise<unknown>
 renameParticipant(id: number, name: string): Promise<Participant>
 changePin(id: number, pin: string, proof?: string): Promise<unknown>
 createReward(input: RewardDraft): Promise<unknown>
 deleteReward(id: number): Promise<unknown>
}
export interface SessionStore {
 getParticipant(): Participant | null
 saveSession(session: LoginResponse): void
 clearSession(broadcast?: boolean): void
 subscribe(listener: () => void): () => void
}
export interface Runtime {
 gateway: FamilyQuestGateway
 session: SessionStore
 downloadBackup(date: string): Promise<void>
 restoreBackup(file: File, proof?: string): Promise<void>
}
