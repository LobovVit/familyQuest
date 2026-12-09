import type { FamilyQuestGateway } from '../application/ports'
import { api, ApiError, API_URL } from './apiClient'

const post = (body: unknown) => ({ method: 'POST', body: JSON.stringify(body) })
let ssoCompletion: ReturnType<FamilyQuestGateway['ssoSession']> | undefined
export const gateway: FamilyQuestGateway = {
 helperAccess: () => api('/api/helper-access'),
 createHelperAccess: input => api('/api/helper-access', post(input)),
 revokeHelperAccess: id => api(`/api/helper-access/${id}`, {method: 'DELETE'}),
 helperTasks: async (token, signal) => {
  const response = await fetch(`${API_URL}/api/helper/tasks`, {
   headers: {Authorization: `Bearer ${token}`},
   credentials: 'omit',
   cache: 'no-store',
   signal,
  })
  if (!response.ok) throw new ApiError('Не удалось открыть дела помощника', response.status)
  return response.json()
 },
 mcpGrants: () => api('/api/mcp-grants'),
 createMCPGrant: (input, proof) => api('/api/mcp-grants', {...post(input), headers:{'X-FamilyQuest-Confirmation':proof}}),
 revokeMCPGrant: id => api(`/api/mcp-grants/${encodeURIComponent(id)}`, {method:'DELETE'}),
 version: async () => {
  const { access, ...server } = await api<import('../domain/version').DeploymentInfo['server'] & { access?: import('../domain/version').DeploymentInfo['access'] }>('/api/version', { cache: 'no-store' })
  return { server, access, web: { version: import.meta.env.VITE_APP_VERSION || 'dev', commit: import.meta.env.VITE_APP_COMMIT || 'unknown', builtAt: import.meta.env.VITE_APP_BUILT_AT || 'unknown' } }
 },
 config: () => api('/api/config'),
 ssoSession: () => ssoCompletion ??= api('/api/account/exchange', post({})),
 restoreAccount: () => api<import('../domain/registration').AccountEntry>('/api/account/restore',post({})).catch(e=>{if(e instanceof ApiError && e.status===401)return null;throw e}),
 registerFamily: input => api('/api/account/family', post(input)),
 selectAccountProfile: (participantId,pin) => api('/api/account/profile',post({participantId,pin})),
 accountLogin: (email, password) => api('/api/account/login', post({email, password})),
 renameFamily: name => api('/api/family/name', {...post({name}), method: 'PUT'}),
 subscription: () => api('/api/subscription'),
 learningPolicy: () => api('/api/learning-policy'),
 learningProfile: id => api(`/api/participants/${id}/learning`),
 saveLearningProfile: (id, profile) => api(`/api/participants/${id}/learning`, {...post(profile), method: 'PUT'}),
 startReading: (id,level) => api('/api/reading/start',post({id,level})),
 completeReading: (id, level) => api('/api/reading/complete', post({ id, level })),
 finishMath: id => api(`/api/math/${encodeURIComponent(id)}/finish`, post({})),
 mathSessions: () => api('/api/math'),
 startMath: settings => api('/api/math', post(settings)),
 answerMath: (id, index, values) => api(`/api/math/${encodeURIComponent(id)}/answers`, post({ index, values })),
 activityRewards: () => api('/api/activity-rewards'),

 familyOverview: date => api(`/api/family/overview?date=${encodeURIComponent(date)}`),
 familyEntries: () => api('/api/family'),
 createFamily: (kind, draft) => api('/api/family', post({ kind, draft })),
 editFamily: (id, version, draft) => api(`/api/family/${id}`, { ...post({ version, draft }), method: 'PUT' }),
 familyAction: (id, version, action) => api(`/api/family/${id}/actions`, post({ version, ...action })),
 participants: () => api('/api/participants'),
 chores: () => api('/api/chores'),
 assignments: () => api('/api/assignments'),
 rewards: () => api('/api/rewards'),
 tasks: date => api(`/api/tasks?date=${date}`),
 leaderboard: (period, date) => api(`/api/leaderboard?period=${period}&date=${date}`),
 ratings: date => api(`/api/behavior-ratings?date=${date}`),
 restoreSession: () => api<import('../domain/models').LoginResponse>('/api/session').catch(error => { if (error instanceof ApiError && error.status === 401) return null; throw error }),
 logout: async () => { const result = await api<{logoutUrl?:string}>('/api/session/logout', post({})); if (result.logoutUrl) window.location.assign(result.logoutUrl); return result },
 confirmParent: pin => api('/api/session/confirm', post({pin})),
 devices: () => api('/api/devices'),
 revokeDevice: (id, proof) => api(`/api/devices/${id}`, {method:'DELETE',headers:{'X-FamilyQuest-Confirmation':proof}}),
 login: (participantId, pin, options) => api('/api/session', post({ participantId, pin, ...options })),
 saveChore: (id, draft) => api(id === 'new' ? '/api/chores' : `/api/chores/${id}`, { ...post(draft), method: id === 'new' ? 'POST' : 'PUT' }),
 completeTask: id => api(`/api/tasks/${id}/complete`, post({})),
 confirmTask: (id, rating) => api(`/api/tasks/${id}/confirm`, post({ rating })),
 rateBehavior: (date, targetParticipantId, rating) => api('/api/behavior-ratings', post({ date, targetParticipantId, rating })),
 createParticipant: input => api('/api/participants', post(input)),
 deleteParticipant: id => api(`/api/participants/${id}`, { method: 'DELETE' }),
 renameParticipant: (id, name) => api(`/api/participants/${id}/name`, { ...post({ name }), method: 'PUT' }),
 changePin: (id, pin, proof) => api(`/api/participants/${id}/pin`, { ...post({ pin }), method: 'PUT',headers:{'X-FamilyQuest-Confirmation':proof ?? ''} }),
 createReward: input => api('/api/rewards', post(input)),
 deleteReward: id => api(`/api/rewards/${id}`, { method: 'DELETE' }),
}
