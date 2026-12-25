import { request, requestBlob, requestForm, requestPage, sendString } from './client'
import type { Page } from './client'
import type {
  Account,
  AccountKeys,
  ActionLog,
  ActionLogSummary,
  ActorPermissions,
  AdminAccountDetail,
  AdminAccountSummary,
  ApiKey,
  ApiKeyCreated,
  AuthChallenge,
  AuthFactor,
  AuthSession,
  AuthorizeClientInfo,
  AuthorizeDecision,
  AuthorizedApp,
  CacheGroup,
  CacheStats,
  CaptchaConfig,
  CaptchaVerification,
  Connection,
  Contact,
  Device,
  DeviceCodeStatus,
  GeographyBucket,
  HandoffIssue,
  MagicSpell,
  Passkey,
  PGPKey,
  PasskeyLoginStart,
  PasskeyRegistrationStart,
  PermissionGroup,
  PermissionGroupDetail,
  PermissionMember,
  PermissionNode,
  Profile,
  QrChallengeCreated,
  SignInConfig,
  QrChallengeStatus,
  Punishment,
  FriendOverview,
  ModulesState,
  Relationship,
  SSHKey,
  RelationshipSummary,
  AdminBadge,
  AdminBoardItem,
  AdminAuthFactor,
  AdminDevice,
  AdminRealm,
  AdminRealmDetail,
  NameHistoryEntry,
  Ticket,
  TicketMessage,
  OnCallAdmin,
  ProgressionDefinition,
  ProgressionUpsert,
  RealmMember,
  SessionChallenge,
  VerificationMark,
  WalletOrder,
  WalletProductSummary,
  WellbeingActivity,
  WellbeingStats,
  Wallet,
  WalletTransaction,
  WalletOverview,
  WalletStats,
  WalletExchangeOption,
  WalletTransferRequest,
  WalletFund,
  Subscription,
  SubscriptionDefinition,
  BillingRecord,
  SubscriptionGift,
  GiftCheckResponse,
  AccountStatus,
  ExperienceRecord,
  SocialCreditRecord,
  ProgressionGrant,
  CheckInStatus,
  CalendarEvent,
  NotableDay,
  FortuneSaying,
  RealmQuota,
  RealmInvite,
  RealmLabel,
  RealmPermissionGrant,
  RealmRoleGrants,
  RealmUserGrants,
  RealmGroupGrants,
  RealmEffectivePermissions,
  RealmGroup,
  RealmGroupMember,
  NfcTag,
  AffiliationSpell,
  NameChangeCardStatus,
  RewindEntry,
  DomainBlock,
  DomainValidationMetric,
  IpCheckResponse,
  GeoResponse,
} from './types'

export type { Page }

// ── Account ──

export const accountApi = {
  me: () => request<Account>('/accounts/me'),
  updateBasicInfo: (body: { nick?: string; language?: string; region?: string }) =>
    request<Account>('/accounts/me', { method: 'PATCH', body }),
  /**
   * The profile patch. `picture_id`/`background_id` carry a Drive file id: an
   * id stores it, and the empty string clears the art. They are write-only —
   * reads come back as resolved `picture`/`background` references.
   */
  updateProfile: (
    body: Partial<Record<keyof Profile, unknown>> & {
      picture_id?: string
      background_id?: string
    },
  ) => request<Profile>('/accounts/me/profile', { method: 'PATCH', body }),
  requestDeletion: () => request<void>('/accounts/me', { method: 'DELETE' }),
  search: (query: string, take = 20) =>
    request<Account[]>('/accounts/search', { query: { query, take } }),
  byName: (name: string) => request<Account>(`/accounts/${encodeURIComponent(name)}`),
  /** Public social-graph summary; mutual_friends needs a session on the call. */
  relationshipSummary: (name: string) =>
    request<RelationshipSummary>(`/accounts/${encodeURIComponent(name)}/relationships`),
}

// ── Relationships ──

/**
 * The social graph: friends, pending requests, blocks, mutes, close friends.
 * Every write answers with the row it changed, so callers reload rather than
 * patch their copy.
 */
export const relationshipApi = {
  /**
   * Every non-pending outgoing row, newest first. The server also reports the
   * full count in X-Total, which can exceed the rows returned.
   */
  list: (query: { take?: number; offset?: number } = {}) =>
    requestPage<Relationship>('/relationships', query),
  /** Pending rows in both directions: incoming requests and the ones sent. */
  requests: () => request<Relationship[]>('/relationships/requests'),
  closeFriends: () => request<Account[]>('/relationships/close-friends'),
  /** Friends with a last-seen presence label; activities stay empty. */
  overview: () => request<FriendOverview[]>('/friends/overview'),
  sendRequest: (accountId: string) =>
    request<Relationship>(`/relationships/${accountId}/friends`, { method: 'POST' }),
  cancelRequest: (accountId: string) =>
    request<void>(`/relationships/${accountId}/friends`, { method: 'DELETE' }),
  acceptRequest: (accountId: string) =>
    request<Relationship>(`/relationships/${accountId}/friends/accept`, { method: 'POST' }),
  declineRequest: (accountId: string) =>
    request<Relationship>(`/relationships/${accountId}/friends/decline`, { method: 'POST' }),
  /** Soft-deletes the outgoing row; the other side keeps its own. */
  removeFriend: (accountId: string) =>
    request<Relationship>(`/relationships/${accountId}`, { method: 'DELETE' }),
  block: (accountId: string) =>
    request<Relationship>(`/relationships/${accountId}/block`, { method: 'POST' }),
  unblock: (accountId: string) =>
    request<Relationship>(`/relationships/${accountId}/block`, { method: 'DELETE' }),
  mute: (accountId: string) =>
    request<Relationship>(`/relationships/${accountId}/mute`, { method: 'POST' }),
  unmute: (accountId: string) =>
    request<Relationship>(`/relationships/${accountId}/mute`, { method: 'DELETE' }),
  addCloseFriend: (accountId: string) =>
    request<Relationship>(`/relationships/${accountId}/close-friend`, { method: 'POST' }),
  removeCloseFriend: (accountId: string) =>
    request<Relationship>(`/relationships/${accountId}/close-friend`, { method: 'DELETE' }),
  /** An empty alias clears it; only the owner ever sees it. */
  updateAlias: (accountId: string, alias: string | null) =>
    request<Relationship>(`/relationships/${accountId}/alias`, {
      method: 'PATCH',
      body: { alias },
    }),
}

// ── Modules ──

/**
 * The resolved module set and capabilities. The console uses it to hide the
 * surfaces a deployment does not serve, so a disabled module never renders a
 * nav entry or a route that would 404.
 */
export const modulesApi = {
  state: () => request<ModulesState>('/modules'),
}

// ── Auth ──

export const authApi = {
  captchaConfig: (query?: {
    prefer?: 'pow' | 'puzzle'
    low_end?: boolean
    provider?: string
  }) => request<CaptchaConfig>('/auth/captcha', { query }),
  verifyCaptcha: (token: string, options?: { provider?: string; action?: string }) =>
    request<CaptchaVerification>('/auth/captcha/verify', {
      method: 'POST',
      body: { token, ...options },
    }),
  /** The shared login page's hand-off policy (cookie hosts + https rule). */
  signInConfig: () => request<SignInConfig>('/auth/sign-in/config'),
  providers: () => request<string[]>('/auth/providers'),
  /**
   * Mints a single-use code handing this session to the app at `redirect_uri`.
   * The console only names where the browser should land; the issuer resolves
   * which registered app that is.
   */
  handoffSession: (body: { redirect_uri: string }) =>
    request<HandoffIssue>('/auth/handoff/session', { method: 'POST', body }),
  handoffToken: (body: { target_uri?: string; redirect_uri?: string }) =>
    request<{ token: string; expires_in: number }>('/auth/handoff/token', { method: 'POST', body }),
  authorizeInfo: (query: Record<string, string>) =>
    request<AuthorizeClientInfo>('/auth/open/authorize', { query }),
  authorizeDecision: (form: URLSearchParams) =>
    requestForm<AuthorizeDecision>('/auth/open/authorize', form),
  /**
   * The device flow's two anonymous calls: the status the approval page polls
   * by user code, and the approve/decline it submits. The user code is the
   * secret here, so both stay unauthenticated; approving is what binds the
   * code to this session.
   */
  deviceCodeStatus: (userCode: string) =>
    request<DeviceCodeStatus>(`/auth/open/device/code/${encodeURIComponent(userCode)}`),
  deviceCodeApprove: (userCode: string) =>
    request<void>(`/auth/open/device/code/${encodeURIComponent(userCode)}/approve`, {
      method: 'POST',
    }),
  deviceCodeDecline: (userCode: string) =>
    request<void>(`/auth/open/device/code/${encodeURIComponent(userCode)}/decline`, {
      method: 'POST',
    }),
  logout: () => request<void>('/auth/logout', { method: 'POST' }),
  pendingChallenges: () => request<AuthChallenge[]>('/auth/challenge/pending'),
  approveChallenge: (id: string) =>
    request<void>(`/auth/challenge/${id}/approve`, { method: 'POST' }),
  declineChallenge: (id: string) =>
    request<void>(`/auth/challenge/${id}/decline`, { method: 'POST' }),
}

// ── Sign-in ──

export const signInApi = {
  startChallenge: (body: {
    account: string
    device_id: string
    device_name: string
    platform: number
  }) => request<AuthChallenge>('/auth/challenge', { method: 'POST', body }),
  challenge: (id: string) => request<AuthChallenge>(`/auth/challenge/${id}`),
  factors: (id: string) => request<AuthFactor[]>(`/auth/challenge/${id}/factors`),
  requestCode: (id: string, factorId: string) =>
    request<void>(`/auth/challenge/${id}/factors/${factorId}`, { method: 'POST' }),
  submitFactor: (id: string, factorId: string, secret: string) =>
    request<AuthChallenge>(`/auth/challenge/${id}`, {
      method: 'PATCH',
      body: { factor_id: factorId, password: secret },
    }),
  exchange: (code: string) =>
    request<{ token: string; refresh_token: string; expires_in: number }>('/auth/token', {
      method: 'POST',
      body: { grant_type: 'authorization_code', code },
    }),
  passkeyDiscoverableStart: (body: { device_id: string; device_name: string; platform: number }) =>
    request<PasskeyLoginStart>('/auth/passkey/start', { method: 'POST', body }),
  passkeyDiscoverableComplete: (
    challengeId: string,
    body: {
      credential_id: string
      client_data_json: string
      authenticator_data: string
      signature: string
      user_handle?: string
    },
  ) =>
    request<AuthChallenge>(`/auth/passkey/${challengeId}/complete`, {
      method: 'POST',
      body,
    }),
  passkeyStart: (challengeId: string) =>
    request<Omit<PasskeyLoginStart, 'auth_challenge_id'>>(
      `/auth/challenge/${challengeId}/passkey/start`,
      { method: 'POST' },
    ),
  passkeyComplete: (
    challengeId: string,
    body: {
      credential_id: string
      client_data_json: string
      authenticator_data: string
      signature: string
      user_handle?: string
    },
  ) =>
    request<AuthChallenge>(`/auth/challenge/${challengeId}/passkey/complete`, {
      method: 'POST',
      body,
    }),
  register: (body: {
    name: string
    nick: string
    email?: string
    password: string
    language: string
    captcha_token?: string
    affiliation_spell?: string
  }) => request<Account>('/accounts', { method: 'POST', body }),
  validateRegistration: (body: { name?: string; email?: string; affiliation_spell?: string }) =>
    request<void>('/accounts/validate', { method: 'POST', body }),
  requestPasswordReset: (body: { account: string; captcha_token: string }) =>
    request<void>('/accounts/recovery/password', { method: 'POST', body }),
  /**
   * Starts a QR login for this browser. The reply's `qr_data` is the payload a
   * signed-in device scans; the web page only polls `qrStatus` afterwards.
   */
  qrGenerate: (body: { device_id: string; device_name?: string; platform: number }) =>
    request<QrChallengeCreated>('/auth/qr/generate', { method: 'POST', body }),
  /** The status of a QR challenge: 0 pending, 1 scanned, 2 approved, 3 declined. */
  qrStatus: (id: string) => request<QrChallengeStatus>(`/auth/qr/${id}`),
  /**
   * Reads a magic spell by the secret word in its emailed link. An expired
   * spell answers 410 (PASSPORT_SPELL_EXPIRED), a wrong or used one 404.
   */
  getSpell: (word: string, signal?: AbortSignal) =>
    request<MagicSpell>(`/spells/${encodeURIComponent(word)}`, { signal }),
  /**
   * Redeems a spell. A password-reset spell consumes the word and installs the
   * new password; a contact-verification spell marks the contact verified.
   */
  applySpell: (word: string, newPassword?: string) =>
    request<void>(`/spells/${encodeURIComponent(word)}/apply`, {
      method: 'POST',
      body: newPassword === undefined ? undefined : { new_password: newPassword },
    }),
  /** Re-sends the email for a spell that never arrived. */
  resendSpell: (id: string) =>
    request<void>(`/spells/${encodeURIComponent(id)}/resend`, { method: 'POST' }),
}

// ── Security ──

export const securityApi = {
  factors: () => request<AuthFactor[]>('/factors'),
  createFactor: (type: number, secret?: string) =>
    request<AuthFactor>('/factors', { method: 'POST', body: { type, secret } }),
  enableFactor: (id: string, code?: string) =>
    request<AuthFactor>(`/factors/${id}/enable`, { method: 'POST', body: code ?? undefined }),
  disableFactor: (id: string) => request<AuthFactor>(`/factors/${id}/disable`, { method: 'POST' }),
  deleteFactor: (id: string) => request<void>(`/factors/${id}`, { method: 'DELETE' }),
  /**
   * Replaces the current password. The current secret is the proof; no emailed
   * magic spell and no elevation round trip are involved.
   */
  changePassword: (currentPassword: string, newPassword: string) =>
    request<void>('/factors/password', {
      method: 'POST',
      body: { current_password: currentPassword, new_password: newPassword },
    }),
  passkeys: () => request<Passkey[]>('/factors/passkey'),
  startPasskeyRegistration: (body: { device_id: string; device_name?: string }) =>
    request<PasskeyRegistrationStart>('/factors/passkey/start', { method: 'POST', body }),
  completePasskeyRegistration: (body: {
    device_id: string
    client_data_json: string
    attestation_object: string
    label: string
  }) => request<Passkey>('/factors/passkey/complete', { method: 'POST', body }),
  updatePasskey: (id: string, label: string) =>
    request<unknown>(`/factors/passkey/${id}`, { method: 'PATCH', body: { label } }),
  deletePasskey: (id: string) => request<void>(`/factors/passkey/${id}`, { method: 'DELETE' }),
  contacts: () => request<Contact[]>('/contacts'),
  createContact: (type: number, content: string) =>
    request<Contact>('/contacts', { method: 'POST', body: { type, content } }),
  verifyContact: (id: string) => request<Contact>(`/contacts/${id}/verify`, { method: 'POST' }),
  setPrimaryContact: (id: string) =>
    request<Contact>(`/contacts/${id}/primary`, { method: 'POST' }),
  setContactPublic: (id: string, isPublic: boolean) =>
    request<Contact>(`/contacts/${id}/public`, { method: isPublic ? 'POST' : 'DELETE' }),
  deleteContact: (id: string) => request<void>(`/contacts/${id}`, { method: 'DELETE' }),
  preferences: () => request<{ mode: string }>('/security/preferences'),
  updatePreferences: (mode: string) =>
    request<{ mode: string }>('/security/preferences', { method: 'PATCH', body: { mode } }),
}

// ── Public keys ──

/**
 * SSH and PGP keys for the signed-in account. The write calls answer with the
 * row they changed; the anonymous `publicFor` listing serves other services.
 */
export const keysApi = {
  ssh: () => request<SSHKey[]>('/keys/ssh'),
  addSSH: (body: { label?: string; public_key: string }) =>
    request<SSHKey>('/keys/ssh', { method: 'POST', body }),
  renameSSH: (id: string, label: string) =>
    request<SSHKey>(`/keys/ssh/${id}`, { method: 'PATCH', body: { label } }),
  deleteSSH: (id: string) => request<void>(`/keys/ssh/${id}`, { method: 'DELETE' }),
  pgp: () => request<PGPKey[]>('/keys/pgp'),
  addPGP: (body: { label?: string; public_key: string }) =>
    request<PGPKey>('/keys/pgp', { method: 'POST', body }),
  renamePGP: (id: string, label: string) =>
    request<PGPKey>(`/keys/pgp/${id}`, { method: 'PATCH', body: { label } }),
  deletePGP: (id: string) => request<void>(`/keys/pgp/${id}`, { method: 'DELETE' }),
  publicFor: (name: string) =>
    request<AccountKeys>(`/accounts/${encodeURIComponent(name)}/keys`),
}

// ── Sessions and devices ──

export const sessionApi = {
  list: (query: { take?: number; offset?: number; type?: number } = {}) =>
    requestPage<AuthSession>('/sessions', query),
  children: (id: string) => requestPage<AuthSession>(`/sessions/${id}/children`, {}),
  revoke: (id: string) => request<void>(`/sessions/${id}`, { method: 'DELETE' }),
  revokeCurrent: () => request<void>('/sessions/current', { method: 'DELETE' }),
  devices: (query: { take?: number; offset?: number } = {}) =>
    requestPage<Device>('/devices', query),
  // Both routes take the device key (`device_id`), not the row's client id.
  deleteDevice: (deviceId: string) =>
    request<void>(`/devices/${encodeURIComponent(deviceId)}`, { method: 'DELETE' }),
  renameDevice: (deviceId: string, label: string) =>
    sendString(`/devices/${encodeURIComponent(deviceId)}/label`, label),
  renameCurrentDevice: (label: string) => sendString('/devices/current/label', label),
}

// ── Apps and keys ──

export const appApi = {
  authorized: () => requestPage<AuthorizedApp>('/authorized-apps', {}),
  deauthorize: (id: string, type: number) =>
    request<void>(`/authorized-apps/${id}`, { method: 'DELETE', query: { type } }),
  updateScopes: (id: string, scopes: string[]) =>
    request<AuthorizedApp>(`/authorized-apps/${id}/scopes`, { method: 'POST', body: { scopes } }),
  keys: () => request<ApiKey[]>('/api-keys'),
  createKey: (label: string, expiredAt?: string) =>
    request<ApiKeyCreated>('/api-keys', { method: 'POST', body: { label, expired_at: expiredAt } }),
  revokeKey: (id: string) => request<void>(`/api-keys/${id}`, { method: 'DELETE' }),
  rotateKey: (id: string) =>
    request<{ token: string }>(`/api-keys/${id}/rotate`, { method: 'POST' }),
  connections: () => request<Connection[]>('/connections'),
  removeConnection: (id: string) => request<void>(`/connections/${id}`, { method: 'DELETE' }),
  setConnectionVisibility: (id: string, isPublic: boolean) =>
    request<Connection>(`/connections/${id}/visibility`, {
      method: 'POST',
      body: { is_public: isPublic },
    }),
}

// ── OAuth apps ──

// ── Activity ──

export const activityApi = {
  list: (query: { action?: string; take?: number; offset?: number } = {}) =>
    requestPage<ActionLog>('/actions', query),
  summary: (query: { days?: number } = {}) =>
    request<ActionLogSummary>('/actions/summary', { query }),
}

// ── Tickets ──

export type TicketQuery = {
  status?: number
  type?: number
  priority?: number
  offset?: number
  take?: number
}

/**
 * Support tickets. `mine` is the account's own queue and every signed-in
 * account may read it; `list` reads the admin queue and is refused for
 * everyone else. Writes answer with the changed ticket so callers can replace
 * their copy instead of guessing what the server did.
 */
export const ticketApi = {
  mine: (query: TicketQuery = {}) => request<Ticket[]>('/tickets/me', { query }),
  list: (query: TicketQuery = {}) => request<Ticket[]>('/tickets', { query }),
  get: (id: string) => request<Ticket>(`/tickets/${encodeURIComponent(id)}`),
  create: (body: {
    title: string
    content: string
    type: number
    priority?: number
    file_ids?: string[]
    resources?: (string | null)[]
  }) => request<Ticket>('/tickets', { method: 'POST', body }),
  reply: (id: string, body: { content: string; file_ids?: string[] }) =>
    request<TicketMessage>(`/tickets/${encodeURIComponent(id)}/messages`, {
      method: 'POST',
      body,
    }),
  setStatus: (id: string, status: number) =>
    request<Ticket>(`/tickets/${encodeURIComponent(id)}/status`, {
      method: 'POST',
      body: { status },
    }),
  assign: (id: string, assigneeId: string | null) =>
    request<Ticket>(`/tickets/${encodeURIComponent(id)}/assign`, {
      method: 'POST',
      body: { assignee_id: assigneeId },
    }),
}

// ── Admin ──

export const adminApi = {
  accounts: (
    query: {
      query?: string
      take?: number
      offset?: number
      activated?: boolean
      hasPunishment?: boolean
    } = {},
  ) => requestPage<AdminAccountSummary>('/admin/accounts', query),
  account: (name: string) =>
    request<AdminAccountDetail>(`/admin/accounts/${encodeURIComponent(name)}`),
  activate: (name: string) =>
    request<Account>(`/admin/accounts/${encodeURIComponent(name)}/activate`, { method: 'POST' }),
  revokeSessions: (name: string) =>
    request<unknown>(`/admin/accounts/${encodeURIComponent(name)}/sessions/revoke`, {
      method: 'POST',
    }),
  suspend: (
    name: string,
    body: { reason: string; type: number; expired_at?: string; revoke_sessions?: boolean },
  ) =>
    request<Punishment>(`/admin/accounts/${encodeURIComponent(name)}/suspend`, {
      method: 'POST',
      body,
    }),
  deleteAccount: (name: string) =>
    request<unknown>(`/admin/accounts/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  deleteDevice: (name: string, deviceId: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/devices/${deviceId}`, {
      method: 'DELETE',
    }),
  renameDevice: (name: string, deviceId: string, label: string) =>
    sendString(`/admin/accounts/${encodeURIComponent(name)}/devices/${deviceId}/label`, label),
  groups: (query: { query?: string; take?: number; offset?: number } = {}) =>
    requestPage<PermissionGroup>('/admin/permissions/groups', query),
  group: (id: string) => request<PermissionGroupDetail>(`/admin/permissions/groups/${id}`),
  createGroup: (key: string) =>
    request<PermissionGroup>('/admin/permissions/groups', { method: 'POST', body: { key } }),
  deleteGroup: (id: string) =>
    request<void>(`/admin/permissions/groups/${id}`, { method: 'DELETE' }),
  grantPermission: (groupId: string, key: string, expiredAt?: string) =>
    request<PermissionNode>(
      `/admin/permissions/groups/${groupId}/permissions/${encodeURIComponent(key)}`,
      { method: 'PUT', body: { value: true, expired_at: expiredAt ?? null } },
    ),
  revokePermission: (groupId: string, key: string) =>
    request<void>(`/admin/permissions/groups/${groupId}/permissions/${encodeURIComponent(key)}`, {
      method: 'DELETE',
    }),
  addMember: (groupId: string, actor: string) =>
    request<PermissionMember>(`/admin/permissions/groups/${groupId}/members/${actor}`, {
      method: 'PUT',
      body: {},
    }),
  removeMember: (groupId: string, actor: string) =>
    request<void>(`/admin/permissions/groups/${groupId}/members/${actor}`, { method: 'DELETE' }),
  actor: (actor: string) =>
    request<ActorPermissions>(`/admin/permissions/actors/${encodeURIComponent(actor)}`),
  cacheStats: () => request<CacheStats>('/admin/cache/stats'),
  cacheGroup: (group: string) =>
    request<CacheGroup>(`/admin/cache/groups/${encodeURIComponent(group)}`),
  clearCacheKey: (key: string) =>
    request<{ scope: string; removed_count: number }>('/admin/cache/keys/clear', {
      method: 'POST',
      body: { key },
    }),
  clearCacheGroup: (group: string) =>
    request<{ scope: string; removed_count: number }>('/admin/cache/groups/clear', {
      method: 'POST',
      body: { group },
    }),
  clearCache: () =>
    request<{ scope: string; removed_count: number }>('/admin/cache/clear', { method: 'POST' }),
  geography: (precision: 'country' | 'city', since?: string) =>
    request<{
      calculated_at: string
      since: string
      precision: 'country' | 'city'
      accounts_with_location: number
      buckets: GeographyBucket[]
    }>('/admin/stats/users/geography', { query: { precision, since } }),
  stats: () => request<WellbeingStats>('/admin/stats'),
  activity: () => request<WellbeingActivity>('/admin/accounts/metrics/activity'),

  // ── Account subresources ──

  accountSessions: (
    name: string,
    query: { take?: number; offset?: number; activeOnly?: boolean; includeChildren?: boolean } = {},
  ) =>
    requestPage<AuthSession>(`/admin/accounts/${encodeURIComponent(name)}/sessions`, query),
  accountSessionChildren: (
    name: string,
    sessionId: string,
    query: { take?: number; offset?: number } = {},
  ) =>
    requestPage<AuthSession>(
      `/admin/accounts/${encodeURIComponent(name)}/sessions/${sessionId}/children`,
      query,
    ),
  accountSessionChallenge: (name: string, sessionId: string) =>
    request<SessionChallenge>(
      `/admin/accounts/${encodeURIComponent(name)}/sessions/${sessionId}/challenge`,
    ),
  revokeAccountSession: (name: string, sessionId: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/sessions/${sessionId}`, {
      method: 'DELETE',
    }),
  accountDevices: (name: string, query: { take?: number; offset?: number } = {}) =>
    requestPage<AdminDevice>(`/admin/accounts/${encodeURIComponent(name)}/devices`, query),
  revokeDeviceSessions: (name: string, deviceId: string) =>
    request<void>(
      `/admin/accounts/${encodeURIComponent(name)}/devices/${deviceId}/sessions/revoke`,
      { method: 'POST' },
    ),
  batchRevokeDevices: (name: string, deviceIds: string[]) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/devices/batch/revoke`, {
      method: 'POST',
      body: { device_ids: deviceIds },
    }),
  accountContacts: (name: string) =>
    request<Contact[]>(`/admin/accounts/${encodeURIComponent(name)}/contacts`),
  createContact: (name: string, body: { type: number; content: string }) =>
    request<Contact>(`/admin/accounts/${encodeURIComponent(name)}/contacts`, {
      method: 'POST',
      body,
    }),
  updateContact: (name: string, contactId: string, body: { type?: number; content?: string }) =>
    request<Contact>(
      `/admin/accounts/${encodeURIComponent(name)}/contacts/${contactId}`,
      { method: 'PATCH', body },
    ),
  requestContactVerification: (name: string, contactId: string) =>
    request<void>(
      `/admin/accounts/${encodeURIComponent(name)}/contacts/${contactId}/verify/request`,
      { method: 'POST' },
    ),
  verifyContact: (name: string, contactId: string, body: { verified_at?: string | null } = {}) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/contacts/${contactId}/verify`, {
      method: 'POST',
      body,
    }),
  unverifyContact: (name: string, contactId: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/contacts/${contactId}/verify`, {
      method: 'DELETE',
    }),
  setPrimaryContact: (name: string, contactId: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/contacts/${contactId}/primary`, {
      method: 'POST',
    }),
  setContactVisibility: (name: string, contactId: string, isPublic: boolean) =>
    request<void>(
      `/admin/accounts/${encodeURIComponent(name)}/contacts/${contactId}/visibility`,
      { method: 'POST', body: { is_public: isPublic } },
    ),
  deleteContact: (name: string, contactId: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/contacts/${contactId}`, {
      method: 'DELETE',
    }),
  batchVerifyContacts: (name: string, contactIds: string[]) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/contacts/batch/verify`, {
      method: 'POST',
      body: { contact_ids: contactIds },
    }),
  accountFactors: (name: string) =>
    request<AdminAuthFactor[]>(`/admin/accounts/${encodeURIComponent(name)}/factors`),
  createFactor: (
    name: string,
    body: { type: number; secret?: string; enable?: boolean; code?: string },
  ) =>
    request<AdminAuthFactor>(`/admin/accounts/${encodeURIComponent(name)}/factors`, {
      method: 'POST',
      body,
    }),
  enableFactor: (name: string, factorId: string) =>
    request<AdminAuthFactor>(
      `/admin/accounts/${encodeURIComponent(name)}/factors/${factorId}/enable`,
      { method: 'POST' },
    ),
  disableFactor: (name: string, factorId: string) =>
    request<AdminAuthFactor>(
      `/admin/accounts/${encodeURIComponent(name)}/factors/${factorId}/disable`,
      { method: 'POST' },
    ),
  resetPasswordFactor: (
    name: string,
    body: { new_password: string; revoke_sessions: boolean },
  ) =>
    request<AdminAuthFactor>(
      `/admin/accounts/${encodeURIComponent(name)}/factors/password/reset`,
      { method: 'POST', body },
    ),
  deleteFactor: (name: string, factorId: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/factors/${factorId}`, {
      method: 'DELETE',
    }),
  accountSpells: (name: string) =>
    request<MagicSpell[]>(`/admin/accounts/${encodeURIComponent(name)}/spells`),
  createSpell: (
    name: string,
    body: { type: number; meta?: Record<string, unknown>; code?: string; send_email?: boolean },
  ) =>
    request<MagicSpell>(`/admin/accounts/${encodeURIComponent(name)}/spells`, {
      method: 'POST',
      body,
    }),
  resendSpell: (name: string, spellId: string, bypassVerify = false) =>
    request<MagicSpell>(`/admin/accounts/${encodeURIComponent(name)}/spells/${spellId}/resend`, {
      method: 'POST',
      body: { bypass_verify: bypassVerify },
    }),
  deleteSpell: (name: string, spellId: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/spells/${spellId}`, {
      method: 'DELETE',
    }),
  accountActionLogSummary: (name: string, query: { days?: number } = {}) =>
    request<ActionLogSummary>(`/admin/accounts/${encodeURIComponent(name)}/action-logs/summary`, {
      query,
    }),
  accountNameHistory: (name: string) =>
    request<NameHistoryEntry[]>(`/admin/accounts/${encodeURIComponent(name)}/name-history`),
  accountConnections: (name: string) =>
    request<Connection[]>(`/admin/accounts/${encodeURIComponent(name)}/connections`),
  accountPasskeys: (name: string) =>
    request<Passkey[]>(`/admin/accounts/${encodeURIComponent(name)}/passkeys`),
  deleteAccountPasskey: (name: string, passkeyId: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/passkeys/${passkeyId}`, {
      method: 'DELETE',
    }),
  accountRelationships: (
    name: string,
    query: { status?: number; take?: number; offset?: number } = {},
  ) =>
    requestPage<Relationship>(`/admin/accounts/${encodeURIComponent(name)}/relationships`, query),
  updateAccountProfile: (name: string, body: Partial<Record<keyof Profile, unknown>>) =>
    request<Profile>(`/admin/accounts/${encodeURIComponent(name)}/profile`, {
      method: 'PATCH',
      body,
    }),

  // ── Punishments ──

  punishmentsCreated: (query: { take?: number; offset?: number } = {}) =>
    requestPage<Punishment>('/admin/accounts/punishments/created', query),
  accountPunishments: (name: string, query: { take?: number; offset?: number } = {}) =>
    requestPage<Punishment>(`/accounts/${encodeURIComponent(name)}/punishments`, query),
  createPunishment: (
    name: string,
    body: {
      reason: string
      type: number
      expired_at?: string | null
      blocked_permissions?: string[]
    },
  ) =>
    request<Punishment>(`/admin/accounts/${encodeURIComponent(name)}/punishments`, {
      method: 'POST',
      body,
    }),
  updatePunishment: (
    name: string,
    punishmentId: string,
    body: {
      reason?: string
      type?: number
      expired_at?: string | null
      blocked_permissions?: string[]
    },
  ) =>
    request<Punishment>(
      `/admin/accounts/${encodeURIComponent(name)}/punishments/${punishmentId}`,
      { method: 'PATCH', body },
    ),
  deletePunishment: (name: string, punishmentId: string) =>
    request<void>(
      `/admin/accounts/${encodeURIComponent(name)}/punishments/${punishmentId}`,
      { method: 'DELETE' },
    ),

  // ── Communications ──

  notify: (body: {
    account_id?: string
    account_ids?: string[]
    broadcast_to_all?: boolean
    topic: string
    title?: string
    subtitle?: string
    body?: string
    action_uri?: string
    push_type?: string
    is_silent?: boolean
    is_savable?: boolean
    meta?: Record<string, unknown>
  }) =>
    request<{
      requested: number
      resolved: number
      sent: number
      skipped: number
      broadcast_to_all: boolean
    }>('/admin/accounts/notifications', { method: 'POST', body }),
  sendEmails: (body: {
    account_id?: string
    account_ids?: string[]
    broadcast_to_all?: boolean
    subject: string
    html_body: string
  }) =>
    request<{
      requested: number
      resolved: number
      sent: number
      skipped: number
      broadcast_to_all: boolean
    }>('/admin/accounts/emails', { method: 'POST', body }),
  exportEmails: (query: {
    accountId?: string
    accountIds?: string[]
    broadcastToAll?: boolean
  }) => requestBlob('/admin/accounts/emails/export', query),
  nightOwl: (name: string, hour: number) =>
    request<unknown>(
      `/admin/accounts/${encodeURIComponent(name)}/notifications/night-owl`,
      { method: 'POST', body: { hour } },
    ),

  // ── Account records ──

  badges: (name: string) =>
    request<AdminBadge[]>(`/admin/accounts/${encodeURIComponent(name)}/badges`),
  grantBadge: (
    name: string,
    body: {
      type: string
      label?: string
      caption?: string
      meta?: Record<string, unknown>
      activated_at?: string | null
      expired_at?: string | null
    },
  ) =>
    request<AdminBadge>(`/admin/accounts/${encodeURIComponent(name)}/badges`, {
      method: 'POST',
      body,
    }),
  activateBadge: (name: string, badgeId: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/badges/${badgeId}/active`, {
      method: 'POST',
    }),
  revokeBadge: (name: string, badgeId: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/badges/${badgeId}`, {
      method: 'DELETE',
    }),
  board: (name: string) =>
    request<AdminBoardItem[]>(`/admin/accounts/${encodeURIComponent(name)}/board`),
  replaceBoard: (name: string, items: Array<Record<string, unknown>>) =>
    request<AdminBoardItem[]>(`/admin/accounts/${encodeURIComponent(name)}/board`, {
      method: 'PUT',
      body: items,
    }),
  updateBoardPayload: (name: string, itemId: string, payload: Record<string, unknown>) =>
    request<AdminBoardItem>(
      `/admin/accounts/${encodeURIComponent(name)}/board/items/${itemId}/payload`,
      { method: 'POST', body: { payload } },
    ),
  deleteBoardItem: (name: string, itemId: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/board/items/${itemId}`, {
      method: 'DELETE',
    }),
  setVerification: (name: string, body: VerificationMark) =>
    request<VerificationMark>(`/admin/accounts/${encodeURIComponent(name)}/verification`, {
      method: 'POST',
      body,
    }),
  clearVerification: (name: string) =>
    request<void>(`/admin/accounts/${encodeURIComponent(name)}/verification`, {
      method: 'DELETE',
    }),
  invalidateCredits: (name: string) =>
    request<unknown>(`/admin/accounts/${encodeURIComponent(name)}/credits`, { method: 'POST' }),

  // ── Realms ──

  realms: (
    query: {
      query?: string
      offset?: number
      take?: number
      isPublic?: boolean
      isCommunity?: boolean
      verified?: boolean
      accountId?: string
    } = {},
  ) => requestPage<AdminRealm>('/admin/realms', query),
  realm: (slug: string) =>
    request<AdminRealmDetail>(`/admin/realms/${encodeURIComponent(slug)}`),
  updateRealm: (
    slug: string,
    body: {
      slug?: string
      name?: string
      description?: string
      is_community?: boolean
      is_public?: boolean
      account_id?: string
    },
  ) =>
    request<AdminRealm>(`/admin/realms/${encodeURIComponent(slug)}`, {
      method: 'PATCH',
      body,
    }),
  setRealmVerification: (slug: string, body: VerificationMark) =>
    request<VerificationMark>(`/admin/realms/${encodeURIComponent(slug)}/verification`, {
      method: 'POST',
      body,
    }),
  clearRealmVerification: (slug: string) =>
    request<void>(`/admin/realms/${encodeURIComponent(slug)}/verification`, {
      method: 'DELETE',
    }),
  realmMembers: (
    slug: string,
    query: { pendingOnly?: boolean; role?: number; offset?: number; take?: number } = {},
  ) => requestPage<RealmMember>(`/admin/realms/${encodeURIComponent(slug)}/members`, query),
  updateRealmMemberRole: (slug: string, memberId: string, role: number) =>
    request<RealmMember>(
      `/admin/realms/${encodeURIComponent(slug)}/members/${memberId}/role`,
      { method: 'PATCH', body: { role } },
    ),
  removeRealmMember: (slug: string, memberId: string) =>
    request<void>(`/admin/realms/${encodeURIComponent(slug)}/members/${memberId}`, {
      method: 'DELETE',
    }),
  deleteRealm: (slug: string) =>
    request<void>(`/admin/realms/${encodeURIComponent(slug)}`, { method: 'DELETE' }),

  // ── Tickets ──

  onCall: () => request<OnCallAdmin[]>('/admin/tickets/on-call'),
  addOnCall: (accountId: string) =>
    request<OnCallAdmin>('/admin/tickets/on-call', {
      method: 'POST',
      body: { account_id: accountId },
    }),
  removeOnCall: (accountId: string) =>
    request<void>(`/admin/tickets/on-call/${accountId}`, { method: 'DELETE' }),

  // ── Progression ──

  achievements: () => request<ProgressionDefinition[]>('/admin/progression/achievements'),
  createAchievement: (body: ProgressionUpsert) =>
    request<ProgressionDefinition>('/admin/progression/achievements', {
      method: 'POST',
      body,
    }),
  updateAchievement: (identifier: string, body: ProgressionUpsert) =>
    request<ProgressionDefinition>(
      `/admin/progression/achievements/${encodeURIComponent(identifier)}`,
      { method: 'PUT', body },
    ),
  toggleAchievement: (identifier: string) =>
    request<ProgressionDefinition>(
      `/admin/progression/achievements/${encodeURIComponent(identifier)}/enable`,
      { method: 'POST' },
    ),
  quests: () => request<ProgressionDefinition[]>('/admin/progression/quests'),
  createQuest: (body: ProgressionUpsert) =>
    request<ProgressionDefinition>('/admin/progression/quests', { method: 'POST', body }),
  updateQuest: (identifier: string, body: ProgressionUpsert) =>
    request<ProgressionDefinition>(`/admin/progression/quests/${encodeURIComponent(identifier)}`, {
      method: 'PUT',
      body,
    }),
  toggleQuest: (identifier: string) =>
    request<ProgressionDefinition>(
      `/admin/progression/quests/${encodeURIComponent(identifier)}/enable`,
      { method: 'POST' },
    ),
  syncProgression: () => request<unknown>('/admin/progression/sync', { method: 'POST' }),
  testProgressionPacket: (body: Record<string, unknown> = {}) =>
    request<unknown>('/admin/progression/test-ws-packet', { method: 'POST', body }),

  // ── Wallet products, payments & subscriptions ──

  walletProduct: () =>
    request<WalletProductSummary>('/admin/wallet-products/golds-resupply-pack'),
  applyWalletOrder: (orderId: string) =>
    request<WalletOrder>(
      `/admin/wallet-products/orders/${encodeURIComponent(orderId)}/apply`,
      { method: 'POST' },
    ),
  paymentTransactions: (query: { take?: number; offset?: number; account_id?: string; wallet_id?: string; currency?: string; status?: number } = {}) =>
    requestPage<WalletTransaction>('/admin/payments/transactions', query),
  paymentOrders: (query: { take?: number; offset?: number; status?: number; currency?: string } = {}) =>
    requestPage<WalletOrder>('/admin/payments/orders', query),
  paymentInboundOrders: (query: { take?: number; offset?: number; provider?: string } = {}) =>
    requestPage<BillingRecord>('/admin/payments/inbound-orders', query),
  modifyWalletBalance: (body: {
    amount: string | number
    currency: string
    account_id?: string
    wallet_id?: string
    remark?: string
    force_operation?: boolean
  }) => request<WalletTransaction>('/admin/payments/balance', { method: 'POST', body }),
  subscriptions: (query: { take?: number; offset?: number; account_id?: string; identifier?: string; status?: number; is_active?: boolean; is_testing?: boolean } = {}) =>
    requestPage<Subscription>('/admin/subscriptions', query),
  subscriptionCatalog: () =>
    request<SubscriptionDefinition[]>('/admin/subscriptions/catalog'),
  upsertSubscriptionDefinition: (body: Record<string, unknown>) =>
    request<SubscriptionDefinition>('/admin/subscriptions/catalog', { method: 'POST', body }),
  deleteSubscriptionDefinition: (identifier: string) =>
    request<void>(`/admin/subscriptions/catalog/${encodeURIComponent(identifier)}`, {
      method: 'DELETE',
    }),
  runSubscriptionMaintenance: (
    job: 'update-expired' | 'activate-pending' | 'cancel-unavailable-in-app-wallet',
    batchSize = 100,
  ) =>
    request<{ affected_count: number }>(`/admin/subscriptions/maintenance/${job}`, {
      method: 'POST',
      body: { batch_size: batchSize },
    }),

  // ── Admin NFC, Presence Providers & Notable Days ──

  nfcTags: (query: { take?: number; offset?: number } = {}) =>
    requestPage<NfcTag>('/admin/nfc/tags', query),
  createAdminNfcTag: (body: Record<string, unknown>) =>
    request<NfcTag>('/admin/nfc/tags', { method: 'POST', body }),
  steamScanAll: () =>
    request<unknown>('/admin/accounts/presences/steam/scan', { method: 'POST' }),
  steamScanAccount: (name: string) =>
    request<unknown>(
      `/admin/accounts/presences/steam/scan/${encodeURIComponent(name)}`,
      { method: 'POST' },
    ),
  createNotableDay: (body: Record<string, unknown>) =>
    request<NotableDay>('/notable-days', { method: 'POST', body }),
  updateNotableDay: (id: string, body: Record<string, unknown>) =>
    request<NotableDay>(`/notable-days/${encodeURIComponent(id)}`, { method: 'PUT', body }),
  deleteNotableDay: (id: string) =>
    request<void>(`/notable-days/${encodeURIComponent(id)}`, { method: 'DELETE' }),
}

// ── Wallet (app.solian.wallet) ──

export const walletApi = {
  primary: () => request<Wallet>('/wallets'),
  all: () => request<Wallet[]>('/wallets/all'),
  get: (id: string) => request<Wallet>(`/wallets/${encodeURIComponent(id)}`),
  create: (body: { name?: string; realm_id?: string } = {}) =>
    request<Wallet>('/wallets', { method: 'POST', body }),
  setDefault: (id: string) =>
    request<Wallet>(`/wallets/${encodeURIComponent(id)}/default`, { method: 'POST' }),
  enablePublicId: (id: string) =>
    request<Wallet>(`/wallets/${encodeURIComponent(id)}/public-id/enable`, { method: 'POST' }),
  disablePublicId: (id: string) =>
    request<Wallet>(`/wallets/${encodeURIComponent(id)}/public-id/disable`, { method: 'POST' }),
  overview: (query: { start_date?: string; end_date?: string } = {}) =>
    request<WalletOverview>('/wallets/overview', { query }),
  stats: (query: { period?: string } = {}) =>
    request<WalletStats>('/wallets/stats', { query }),
  transactions: (query: { take?: number; offset?: number; wallet_id?: string; currency?: string } = {}) =>
    requestPage<WalletTransaction>('/wallets/transactions', query),
  pendingTransactions: () => request<WalletTransaction[]>('/wallets/transactions/pending'),
  confirmTransaction: (id: string) =>
    request<WalletTransaction>(`/wallets/transactions/${encodeURIComponent(id)}/confirm`, {
      method: 'POST',
    }),
  rejectTransaction: (id: string) =>
    request<WalletTransaction>(`/wallets/transactions/${encodeURIComponent(id)}/reject`, {
      method: 'POST',
    }),
  orders: (query: { take?: number; offset?: number } = {}) =>
    requestPage<WalletOrder>('/wallets/orders', query),
  exchangeOptions: () => request<WalletExchangeOption[]>('/wallets/exchange'),
  exchange: (body: { amount: string | number; currency: string; wallet_id?: string; remark?: string }) =>
    request<unknown>('/wallets/exchange', { method: 'POST', body }),
  transfer: (body: {
    amount: string | number
    currency: string
    remark?: string
    payer_wallet_id?: string
    payee_account_id?: string
    payee_wallet_id?: string
    payee_public_id?: string
    pin_code?: string
    freeze?: boolean
    require_confirmation?: boolean
  }) => request<WalletTransaction>('/wallets/transfer', { method: 'POST', body }),
  createTransferRequest: (body: {
    amount: string | number
    currency: string
    remark?: string
    wallet_id?: string
    expiration_hours?: number
    freeze?: boolean
    require_confirmation?: boolean
  }) => request<WalletTransferRequest>('/wallets/transfer/requests', { method: 'POST', body }),
  getTransferRequest: (id: string) =>
    request<WalletTransferRequest>(`/wallets/transfer/requests/${encodeURIComponent(id)}`),
  funds: (query: { take?: number; offset?: number } = {}) =>
    requestPage<WalletFund>('/wallets/funds', query),
  getFund: (id: string) => request<WalletFund>(`/wallets/funds/${encodeURIComponent(id)}`),
  createFund: (body: Record<string, unknown>) =>
    request<WalletFund>('/wallets/funds', { method: 'POST', body }),
  receiveFund: (id: string) =>
    request<unknown>(`/wallets/funds/${encodeURIComponent(id)}/receive`, { method: 'POST' }),
  contributeFund: (id: string, amount: string | number) =>
    request<unknown>(`/wallets/funds/${encodeURIComponent(id)}/contribute`, {
      method: 'POST',
      body: { amount },
    }),
}

// ── Subscriptions & Gifts (app.solian.wallet) ──

export const subscriptionApi = {
  catalog: () => request<SubscriptionDefinition[]>('/subscriptions/catalog'),
  groups: () => request<unknown[]>('/subscriptions/groups'),
  mine: () => request<Subscription[]>('/subscriptions'),
  billing: (query: { take?: number; offset?: number } = {}) =>
    requestPage<BillingRecord>('/subscriptions/billing', query),
  pendingActivations: () => request<Subscription[]>('/subscriptions/pending-activations'),
  activateGroup: (groupIdentifier: string, subscriptionId?: string) =>
    request<Subscription>(`/subscriptions/groups/${encodeURIComponent(groupIdentifier)}/activate`, {
      method: 'POST',
      body: subscriptionId ? { subscription_id: subscriptionId } : {},
    }),
  create: (body: {
    identifier: string
    payment_method: string
    payment_details?: { currency: string; order_id?: string }
    coupon?: string
    cycle_duration_days?: number
    is_free_trial?: boolean
    is_auto_renewal?: boolean
  }) => request<Subscription>('/subscriptions', { method: 'POST', body }),
  cancel: (identifier: string) =>
    request<Subscription>(`/subscriptions/${encodeURIComponent(identifier)}/cancel`, {
      method: 'POST',
    }),
  checkoutPaddle: (identifier: string, providerReferenceId?: string) =>
    request<{ checkout_url: string; transaction_id: string }>(
      `/subscriptions/${encodeURIComponent(identifier)}/checkout/paddle`,
      { method: 'POST', body: providerReferenceId ? { provider_reference_id: providerReferenceId } : {} },
    ),
  checkoutAfdian: (identifier: string, providerReferenceId?: string) =>
    request<{ checkout_url: string; plan_id: string }>(
      `/subscriptions/${encodeURIComponent(identifier)}/checkout/afdian`,
      { method: 'POST', body: providerReferenceId ? { provider_reference_id: providerReferenceId } : {} },
    ),
  giftsSent: () => request<SubscriptionGift[]>('/subscriptions/gifts/sent'),
  giftsReceived: () => request<SubscriptionGift[]>('/subscriptions/gifts/received'),
  checkGift: (giftCode: string) =>
    request<GiftCheckResponse>(`/subscriptions/gifts/check/${encodeURIComponent(giftCode)}`),
  redeemGift: (giftCode: string) =>
    request<{ gift: SubscriptionGift; subscription: Subscription }>('/subscriptions/gifts/redeem', {
      method: 'POST',
      body: { gift_code: giftCode },
    }),
  cancelGift: (giftId: string) =>
    request<void>(`/subscriptions/gifts/${encodeURIComponent(giftId)}/cancel`, { method: 'POST' }),
}

export const walletProductApi = {
  catalog: () => request<WalletProductSummary[]>('/wallet-products/catalog'),
  checkoutPaddle: (providerReferenceId?: string) =>
    request<{ checkout_url: string }>('/wallet-products/golds-resupply-pack/checkout/paddle', {
      method: 'POST',
      body: providerReferenceId ? { provider_reference_id: providerReferenceId } : {},
    }),
  checkoutAfdian: (providerReferenceId?: string) =>
    request<{ checkout_url: string }>('/wallet-products/golds-resupply-pack/checkout/afdian', {
      method: 'POST',
      body: providerReferenceId ? { provider_reference_id: providerReferenceId } : {},
    }),
}

export const orderApi = {
  mine: (query: { take?: number; offset?: number } = {}) =>
    requestPage<WalletOrder>('/orders/mine', query),
  /** Public order read used by the checkout page (third-party orders included). */
  get: (id: string) => request<WalletOrder>(`/orders/${encodeURIComponent(id)}`),
  getMine: (id: string) => request<WalletOrder>(`/orders/mine/${encodeURIComponent(id)}`),
  pay: (id: string, body: { payer_wallet_id?: string; pin_code?: string } = {}) =>
    request<WalletOrder>(`/orders/${encodeURIComponent(id)}/pay`, { method: 'POST', body }),
}

// ── Account Status (statusctl) ──

export const statusApi = {
  mine: () => request<AccountStatus | null>('/accounts/me/statuses'),
  create: (body: Partial<AccountStatus>) =>
    request<AccountStatus>('/accounts/me/statuses', { method: 'POST', body }),
  update: (body: Partial<AccountStatus>) =>
    request<AccountStatus>('/accounts/me/statuses', { method: 'PATCH', body }),
  clear: () => request<void>('/accounts/me/statuses', { method: 'DELETE' }),
  byName: (name: string) =>
    request<AccountStatus | null>(`/accounts/${encodeURIComponent(name)}/statuses`),
}

// ── Account Records (app.solian.id.accountrecords) ──

export const accountRecordsApi = {
  badges: () => request<AdminBadge[]>('/accounts/me/badges'),
  activateBadge: (id: string) =>
    request<void>(`/accounts/me/badges/${encodeURIComponent(id)}/active`, { method: 'POST' }),
  /** Experience records, newest first; the current totals live on the profile. */
  leveling: (query: { take?: number; offset?: number } = {}) =>
    requestPage<ExperienceRecord>('/accounts/me/leveling', query),
  /** The effective social credit score, computed across unexpired records. */
  credits: () => request<number>('/accounts/me/credits'),
  creditsHistory: (query: { take?: number; offset?: number } = {}) =>
    requestPage<SocialCreditRecord>('/accounts/me/credits/history', query),
  experience: (query: { take?: number; offset?: number } = {}) =>
    requestPage<ExperienceRecord>('/accounts/me/actions', query),
  board: () => request<AdminBoardItem[]>('/accounts/me/board'),
  replaceBoard: (items: Array<Record<string, unknown>>) =>
    request<AdminBoardItem[]>('/accounts/me/board', { method: 'PUT', body: items }),
  publicBadges: (name: string) =>
    request<AdminBadge[]>(`/accounts/${encodeURIComponent(name)}/badges`),
  publicBoard: (name: string) =>
    request<AdminBoardItem[]>(`/accounts/${encodeURIComponent(name)}/board`),
  publicCredits: (name: string) =>
    request<Record<string, unknown>>(`/accounts/${encodeURIComponent(name)}/credits`),
}

// ── Progression (app.solian.id.progression) ──

export const progressionApi = {
  achievements: () => request<Array<Record<string, unknown>>>('/accounts/me/progression/achievements'),
  achievementStats: () => request<Record<string, unknown>>('/accounts/me/progression/achievements/stats'),
  quests: () => request<Array<Record<string, unknown>>>('/accounts/me/progression/quests'),
  grants: (query: { take?: number; offset?: number } = {}) =>
    requestPage<ProgressionGrant>('/accounts/me/progression/grants', query),
}

// ── Account Events (app.solian.id.accountevents) ──

export const accountEventsApi = {
  checkInStatus: () => request<CheckInStatus>('/accounts/me/check-in'),
  doCheckIn: (body: { captcha_token?: string } = {}) =>
    request<CheckInStatus>('/accounts/me/check-in', { method: 'POST', body }),
  calendar: (query: { start?: string; end?: string } = {}) =>
    request<Record<string, unknown>>('/accounts/me/calendar', { query }),
  events: (query: { take?: number; offset?: number } = {}) =>
    request<CalendarEvent[]>('/accounts/me/calendar/events', { query }),
  createEvent: (body: Record<string, unknown>) =>
    request<CalendarEvent>('/accounts/me/calendar/events', { method: 'POST', body }),
  updateEvent: (id: string, body: Record<string, unknown>) =>
    request<CalendarEvent>(`/accounts/me/calendar/events/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body,
    }),
  deleteEvent: (id: string) =>
    request<void>(`/accounts/me/calendar/events/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  countdown: () => request<Array<Record<string, unknown>>>('/accounts/me/calendar/countdown'),
  notableDays: () => request<NotableDay[]>('/notable-days'),
  randomFortune: () => request<FortuneSaying>('/fortune/random'),
}

// ── Realms (app.solian.id.realm) ──

export const realmApi = {
  mine: () => request<AdminRealm[]>('/realms'),
  publicList: (query: { take?: number; offset?: number; query?: string } = {}) =>
    requestPage<AdminRealm>('/realms/public', query),
  quota: () => request<RealmQuota>('/realms/quota'),
  invites: () => request<RealmInvite[]>('/realms/invites'),
  acceptInvite: (slug: string) =>
    request<unknown>(`/realms/invites/${encodeURIComponent(slug)}/accept`, { method: 'POST' }),
  declineInvite: (slug: string) =>
    request<void>(`/realms/invites/${encodeURIComponent(slug)}/decline`, { method: 'POST' }),
  get: (slug: string) => request<AdminRealm>(`/realms/${encodeURIComponent(slug)}`),
  create: (body: { slug: string; name: string; description?: string; is_community?: boolean; is_public?: boolean }) =>
    request<AdminRealm>('/realms', { method: 'POST', body }),
  update: (slug: string, body: { name?: string; description?: string; is_community?: boolean; is_public?: boolean }) =>
    request<AdminRealm>(`/realms/${encodeURIComponent(slug)}`, { method: 'PATCH', body }),
  delete: (slug: string) =>
    request<void>(`/realms/${encodeURIComponent(slug)}`, { method: 'DELETE' }),
  join: (slug: string) =>
    request<RealmMember>(`/realms/${encodeURIComponent(slug)}/members/me`, { method: 'POST' }),
  leave: (slug: string) =>
    request<void>(`/realms/${encodeURIComponent(slug)}/members/me`, { method: 'DELETE' }),
  members: (slug: string, query: { take?: number; offset?: number; query?: string } = {}) =>
    requestPage<RealmMember>(`/realms/${encodeURIComponent(slug)}/members`, {
      ...query,
      // The server filters by an account-name search under `accountName`.
      accountName: query.query || undefined,
      query: undefined,
    }),
  /** The signed-in account's active membership. */
  membership: (slug: string) =>
    request<RealmMember>(`/realms/${encodeURIComponent(slug)}/members/me`),
  /** Kicks a member; memberId is the member's account id. */
  removeMember: (slug: string, accountId: string) =>
    request<void>(
      `/realms/${encodeURIComponent(slug)}/members/${encodeURIComponent(accountId)}`,
      { method: 'DELETE' },
    ),
  /** Sets a member's role; the server expects a bare JSON number body. */
  setMemberRole: (slug: string, accountId: string, role: number) =>
    request<RealmMember>(
      `/realms/${encodeURIComponent(slug)}/members/${encodeURIComponent(accountId)}/role`,
      { method: 'PATCH', body: role },
    ),
  labels: (slug: string) => request<RealmLabel[]>(`/realms/${encodeURIComponent(slug)}/labels`),
  boosts: (slug: string) => request<Record<string, unknown>>(`/realms/${encodeURIComponent(slug)}/boosts`),
  /** The signed-in member's resolved permission map. */
  effectivePermissions: (slug: string) =>
    request<RealmEffectivePermissions>(
      `/realms/${encodeURIComponent(slug)}/permissions/effective`,
    ),
  roleGrants: (slug: string) =>
    request<RealmRoleGrants[]>(`/realms/${encodeURIComponent(slug)}/permissions/grants/roles`),
  setRoleGrants: (slug: string, roleLevel: number, grants: RealmPermissionGrant[]) =>
    request<RealmRoleGrants>(
      `/realms/${encodeURIComponent(slug)}/permissions/grants/roles/${roleLevel}`,
      { method: 'PUT', body: { grants } },
    ),
  userGrants: (slug: string, accountId: string) =>
    request<RealmUserGrants | null>(
      `/realms/${encodeURIComponent(slug)}/permissions/grants/users/${encodeURIComponent(accountId)}`,
    ),
  setUserGrants: (slug: string, accountId: string, grants: RealmPermissionGrant[]) =>
    request<RealmUserGrants>(
      `/realms/${encodeURIComponent(slug)}/permissions/grants/users/${encodeURIComponent(accountId)}`,
      { method: 'PUT', body: { grants } },
    ),
  groups: (slug: string) => request<RealmGroup[]>(`/realms/${encodeURIComponent(slug)}/groups`),
  createGroup: (slug: string, body: { name: string; description?: string }) =>
    request<RealmGroup>(`/realms/${encodeURIComponent(slug)}/groups`, { method: 'POST', body }),
  deleteGroup: (slug: string, groupId: string) =>
    request<void>(
      `/realms/${encodeURIComponent(slug)}/groups/${encodeURIComponent(groupId)}`,
      { method: 'DELETE' },
    ),
  groupMembers: (slug: string, groupId: string) =>
    request<RealmGroupMember[]>(
      `/realms/${encodeURIComponent(slug)}/groups/${encodeURIComponent(groupId)}/members`,
    ),
  addGroupMember: (slug: string, groupId: string, accountId: string) =>
    request<void>(
      `/realms/${encodeURIComponent(slug)}/groups/${encodeURIComponent(groupId)}/members`,
      { method: 'POST', body: { account_id: accountId } },
    ),
  removeGroupMember: (slug: string, groupId: string, accountId: string) =>
    request<void>(
      `/realms/${encodeURIComponent(slug)}/groups/${encodeURIComponent(groupId)}/members/${encodeURIComponent(accountId)}`,
      { method: 'DELETE' },
    ),
  groupGrants: (slug: string, groupId: string) =>
    request<RealmGroupGrants>(
      `/realms/${encodeURIComponent(slug)}/permissions/grants/groups/${encodeURIComponent(groupId)}`,
    ),
  setGroupGrants: (slug: string, groupId: string, grants: RealmPermissionGrant[]) =>
    request<RealmGroupGrants>(
      `/realms/${encodeURIComponent(slug)}/permissions/grants/groups/${encodeURIComponent(groupId)}`,
      { method: 'PUT', body: { grants } },
    ),
}

// ── NFC (app.solian.id.nfc) ──

export const nfcApi = {
  info: () => request<Record<string, unknown>>('/nfc'),
  lookup: (uid: string) => request<NfcTag>('/nfc/lookup', { query: { uid } }),
  tags: () => request<NfcTag[]>('/nfc/tags'),
  claim: (body: { uid?: string; code?: string; label?: string }) =>
    request<NfcTag>('/nfc/tags/claim', { method: 'POST', body }),
  update: (tagId: string, body: { label?: string; action?: string; payload?: string }) =>
    request<NfcTag>(`/nfc/tags/${encodeURIComponent(tagId)}`, { method: 'PATCH', body }),
  lock: (tagId: string) =>
    request<NfcTag>(`/nfc/tags/${encodeURIComponent(tagId)}/lock`, { method: 'POST' }),
  delete: (tagId: string) =>
    request<void>(`/nfc/tags/${encodeURIComponent(tagId)}`, { method: 'DELETE' }),
}

// ── Purchases (app.solian.id.purchases) ──

export const purchasesApi = {
  affiliations: () => request<AffiliationSpell[]>('/affiliations'),
  createAffiliation: (body: { type?: number; expires_at?: string } = {}) =>
    request<AffiliationSpell>('/affiliations', { method: 'POST', body }),
  purchaseAffiliation: (body: Record<string, unknown> = {}) =>
    request<unknown>('/affiliations/purchase', { method: 'POST', body }),
  deleteAffiliation: (id: string) =>
    request<void>(`/affiliations/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  nameChangeCard: () => request<NameChangeCardStatus>('/accounts/me/name-change-card'),
  orderNameChangeCard: () =>
    request<WalletOrder>('/accounts/me/name-change-card/order', { method: 'POST' }),
  useNameChangeCard: (newName: string) =>
    request<Account>('/accounts/me/name-change-card/use', {
      method: 'POST',
      body: { name: newName },
    }),
}

// ── Rewind (app.solian.id.rewind) ──

export const rewindApi = {
  mine: () => request<RewindEntry[]>('/rewind/me'),
  byCode: (code: string) => request<RewindEntry>(`/rewind/${encodeURIComponent(code)}`),
  setPublic: (year: number) =>
    request<RewindEntry>(`/rewind/me/${year}/public`, { method: 'POST' }),
  setPrivate: (year: number) =>
    request<RewindEntry>(`/rewind/me/${year}/private`, { method: 'POST' }),
}

// ── Domain Trust (app.solian.id.domaintrust) ──

export const domainTrustApi = {
  list: (query: { take?: number; offset?: number; query?: string } = {}) =>
    requestPage<DomainBlock>('/domain-blocks', query),
  metrics: (query: { take?: number; offset?: number } = {}) =>
    requestPage<DomainValidationMetric>('/domain-blocks/metrics', query),
  check: (domain: string) =>
    request<Record<string, unknown>>('/domain-blocks/check', { query: { domain } }),
  validate: (url: string) =>
    request<Record<string, unknown>>('/domain-blocks/validate', { method: 'POST', body: { url } }),
  create: (body: { domain: string; reason?: string; severity?: number; is_active?: boolean }) =>
    request<DomainBlock>('/domain-blocks', { method: 'POST', body }),
  update: (id: string, body: { domain?: string; reason?: string; severity?: number; is_active?: boolean }) =>
    request<DomainBlock>(`/domain-blocks/${encodeURIComponent(id)}`, { method: 'PATCH', body }),
  delete: (id: string) =>
    request<void>(`/domain-blocks/${encodeURIComponent(id)}`, { method: 'DELETE' }),
}

// ── IP Check (app.solian.id.ipcheck) ──

export const ipCheckApi = {
  check: () => request<IpCheckResponse>('/ip-check'),
  geo: () => request<GeoResponse>('/ip-check/geo'),
}

// ── Well-known (app.solian.wellknown) ──

export const wellknownApi = {
  landing: () => request<Record<string, unknown>>('/landing'),
}
