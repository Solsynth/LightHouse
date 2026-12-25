// Canonical wire types for the Stargate API (internal/httpserver). Field
// names follow the server's snake_case JSON exactly; anything omitted here is
// omitted on purpose (the API never emits it).

export interface ApiError {
  code: string
  message: string
  status: number
  detail?: string
  traceId?: string
  errors?: Record<string, string[]>
  meta?: unknown
}

export interface Account {
  id: string
  name: string
  nick: string
  language: string
  region: string
  activated_at?: string
  is_superuser: boolean
  automated_id?: string
  profile?: Profile
  contacts?: Contact[]
  badges?: unknown[]
  perk_level: number
  created_at?: string
  updated_at?: string
  deleted_at?: string
}

/** One compiled-in module, as reported by GET /api/modules. */
export interface ModuleInfo {
  id: string
  kind: 'feature' | 'integration'
}

/** The resolved module set plus the capabilities it exposes. */
export interface ModulesState {
  modules: ModuleInfo[]
  capabilities: string[]
}

/**
 * Public social-graph summary for an account. `mutual_friends` is present only
 * when the request carried a session and the viewer is not the account itself.
 */
export interface RelationshipSummary {
  followers: number
  following: number
  mutual_friends?: number
}

/**
 * One directed row of the social graph (`account_relationships`). A friendship
 * is two rows, one in each direction, written on accept. `status` is the wire
 * enum: -100 blocked, -50 muted, 0 pending, 100 friends, 200 close friend.
 */
export interface Relationship {
  account_id: string
  account?: Account
  related_id: string
  related?: Account
  status: number
  alias?: string
  expired_at?: string
  degrade_to_status?: number
  created_at?: string
  updated_at?: string
  deleted_at?: string
}

/**
 * A friend as `GET /api/friends/overview` reports it. Presence is a
 * last-seen heuristic (online within five minutes), and activities are always
 * empty until the presence service gains a batch read.
 */
export interface FriendOverview {
  account: Account
  status: {
    account_id: string
    is_online: boolean
    is_idle: boolean
    label: string
    created_at?: string
    updated_at?: string
  }
  activities: unknown[]
}

export interface Profile {
  id: string
  first_name?: string
  middle_name?: string
  last_name?: string
  bio?: string
  gender?: string
  pronouns?: string
  time_zone?: string
  location?: string
  links?: Link[]
  username_color?: UsernameColor
  birthday?: string
  verification?: VerificationMark
  last_seen_at?: string
  active_badge?: unknown
  experience: number
  level: number
  leveling_progress: number
  social_credits: number
  social_credits_level: number
  picture?: { id?: string; url?: string }
  background?: { id?: string; url?: string }
  account_id: string
  created_at?: string
  updated_at?: string
}

export interface Link {
  name: string
  url: string
}

export interface UsernameColor {
  type: string
  value?: string
  direction?: string
  colors?: string[]
}

export interface Contact {
  id: string
  type: number
  verified_at?: string
  is_primary: boolean
  is_public: boolean
  content: string
  account_id: string
  created_at?: string
  updated_at?: string
}

export interface AuthFactor {
  id: string
  type: number
  trustworthy: number
  enabled_at?: string
  expired_at?: string
  account_id: string
  created_at?: string
  updated_at?: string
  deleted_at?: string | null
  created_response?: Record<string, unknown>
}

export interface GeoPoint {
  latitude?: number
  longitude?: number
  country_code?: string
  country?: string
  city?: string
}

export interface AuthSession {
  id: string
  label?: string
  last_granted_at?: string
  expired_at?: string
  audiences: string[]
  scopes: string[]
  ip_address?: string
  user_agent?: string
  location?: GeoPoint
  type: number
  account_id: string
  created_at?: string
  updated_at?: string
  is_current?: boolean
  children_count?: number
  category?: string
  trusted?: boolean
  is_online: boolean
  is_temporary?: boolean
  auto_renewable?: boolean
  /** The OAuth/custom app that obtained this session, when one did. */
  app_id?: string
  client_id?: string
}

export interface Device {
  id: string
  platform: number
  device_name: string
  device_label?: string
  device_id: string
  account_id: string
  category?: string
  trusted?: boolean
  is_online: boolean
  sessions: AuthSession[]
}

export interface Connection {
  id: string
  provider: string
  provided_identifier: string
  meta?: Record<string, unknown>
  last_used_at?: string
  is_public: boolean
  account_id: string
  created_at?: string
  updated_at?: string
  registered_at?: string
}

export interface AuthorizedApp {
  id: string
  app_id: string
  type: number
  app_slug?: string
  app_name?: string
  app_description?: string
  scopes: string[]
  last_authorized_at?: string
  last_used_at?: string
}

export interface ApiKey {
  id: string
  label: string
  app_id?: string
  created_at?: string
  expired_at?: string
}

export interface ApiKeyCreated extends ApiKey {
  token: string
}

export interface AuthChallenge {
  id: string
  expired_at?: string
  step_remain: number
  step_total: number
  failed_attempts: number
  blacklist_factors: string[]
  audiences: string[]
  scopes: string[]
  ip_address?: string
  user_agent?: string
  device_id: string
  device_name?: string
  platform: number
  location?: GeoPoint
  account_id: string
  approved_at?: string
  declined_at?: string
  created_at?: string
  updated_at?: string
  purpose?: string
  sudo_until?: string
}

export interface TokenPair {
  token: string
  refresh_token: string
  expires_in: number
  refresh_expires_in: number
}

export interface AuthIdentity {
  id: string
  name: string
  nick: string
  language: string
  region: string
  is_superuser: boolean
  activated_at?: string
  session_id: string
  token_type: string
}

export interface ActionLog {
  id: string
  action: string
  meta?: Record<string, unknown>
  user_agent?: string
  ip_address?: string
  location?: GeoPoint
  account_id: string
  session_id?: string
  created_at?: string
}

/** One action type's count inside an action-log summary window. */
export interface ActionLogSummaryGroup {
  action: string
  count: number
  last_at: string
}

/** One UTC day's action count in an action-log summary. */
export interface ActionLogSummaryBucket {
  start: string
  count: number
}

/**
 * Grouped action-log rollup from GET /api/actions/summary. `total` is
 * all-time; the rolling counts and the groups/buckets cover the requested
 * `days` window.
 */
export interface ActionLogSummary {
  days: number
  since: string
  until: string
  total: number
  last_24h: number
  last_7d: number
  last_30d: number
  groups: ActionLogSummaryGroup[]
  buckets: ActionLogSummaryBucket[]
}

export interface AdminAccountSummary {
  account: Account
  primary_email?: string
  contact_count: number
  auth_factor_count: number
  has_password: boolean
  active_session_count: number
  active_device_count: number
  active_punishment?: Punishment
}

export interface AdminAuthFactor {
  id: string
  type: number
  trustworthy: number
  has_secret: boolean
  config?: Record<string, unknown>
  enabled_at?: string
  expired_at?: string
  created_at?: string
  updated_at?: string
}

export interface AdminAccountDetail {
  account: Account
  contacts: Contact[]
  auth_factors: AdminAuthFactor[]
  active_session_count: number
  active_device_count: number
  active_punishment?: Punishment
  active_punishments: Punishment[]
  punishment_overview?: Punishment
  connection_count: number
  passkey_count: number
}

export interface Punishment {
  id: string
  reason: string
  expired_at?: string
  type: number
  blocked_permissions?: string[]
  account_id: string
  creator_id?: string
  created_at?: string
  account?: Account
  creator?: Account
}

export interface PermissionGroup {
  id: string
  key: string
  node_count: number
  member_count: number
  created_at?: string
  updated_at?: string
}

export interface PermissionNode {
  id: string
  type: number
  actor: string
  key: string
  value?: unknown
  expired_at?: string
  affected_at?: string
  group_id?: string
  created_at?: string
  updated_at?: string
}

export interface PermissionMember {
  group_id: string
  actor: string
  expired_at?: string
  affected_at?: string
  created_at?: string
  updated_at?: string
}

export interface PermissionGroupDetail {
  group: { id: string; key: string; created_at?: string; updated_at?: string }
  nodes: PermissionNode[]
  node_total: number
  members: PermissionMember[]
  member_total: number
}

export interface ActorPermissions {
  actor: string
  direct_permissions: PermissionNode[]
  effective_permissions: PermissionNode[]
  groups: Array<PermissionMember & { group_key: string }>
}

export interface CacheStats {
  keyspace_hits: number
  keyspace_misses: number
  total_commands_processed: number
  evicted_keys: number
  expired_keys: number
  connected_clients: number
  used_memory_bytes: number
  read_count: number
  hit_ratio: number
}

export interface CacheGroup {
  group: string
  count: number
  keys: string[]
}

export interface GeographyBucket {
  country_code: string
  country?: string
  city?: string
  latitude: number
  longitude: number
  user_count: number
}

export interface CaptchaConfig {
  provider: string
  apiKey: string
  kind?: 'pow' | 'puzzle'
  endpoint?: string
  scriptUrl?: string
  prefer?: 'pow' | 'puzzle'
  available?: CaptchaConfig[]
}

/** Result of POST /api/auth/captcha/verify. */
export interface CaptchaVerification {
  success: boolean
  /** Unified proof JWT accepted in place of a provider token. */
  token?: string
  expires_in?: number
  expires_at?: string
  provider?: string
  kind?: 'pow' | 'puzzle'
  action?: string
}

/**
 * The shared login page's landing policy from GET /api/auth/sign-in/config.
 *
 * `cookie_hosts` are the origins the session cookie reaches ([auth]
 * cookieDomain and its subdomains, plus the site host) — a sign-in that lands
 * there is a plain navigation, already signed in. `handoff_hosts` are the
 * registered hand-off clients whose hosts no cookie can reach; those finish by
 * a single-use code exchange. `require_https` mirrors the Secure flag on the
 * session cookie.
 */
export interface SignInConfig {
  cookie_hosts: string[]
  handoff_hosts: string[]
  require_https: boolean
}

/**
 * A single-use cross-domain hand-off code from POST /api/auth/handoff/session.
 * The console appends `code` to `redirect_uri` and navigates: the app's own
 * server redeems it, because the session cookie cannot reach that origin.
 */
export interface HandoffIssue {
  code: string
  redirect_uri: string
  expires_in: number
}

export interface PasskeyLoginStart {
  challenge: string
  rp_id: string
  allow_credentials: Array<{ type: string; id: string; transports: string[] }>
  timeout: number
  user_verification: string
  auth_challenge_id: string
}

/** Credential row returned by GET /api/factors/passkey. */
export interface Passkey {
  id: string
  label: string
  created_at?: string
  updated_at?: string
}

/** Server-issued options for a WebAuthn registration ceremony. */
export interface PasskeyRegistrationStart {
  challenge: string
  rp_id: string
  rp_name: string
  user_id: string
  user_name: string
  display_name: string
  pub_key_cred_params: Array<{ type: string; alg: number }>
  timeout: number
}

/**
 * A Drive file reference as the API serializes it. `url` addresses the file
 * directly; every other field is render metadata.
 */
export interface CloudFileRef {
  id: string
  name?: string
  url?: string
  mime_type?: string
  size?: number
  hash?: string
  blurhash?: string
  width?: number
  height?: number
}

/** Client metadata returned by GET /api/auth/open/authorize. */
export interface AuthorizeClientInfo {
  client_id: string
  client_name?: string
  picture?: CloudFileRef
  background?: CloudFileRef
  home_uri?: string
  policy_uri?: string
  terms_of_service_uri?: string
  response_types?: string
  scopes: string[]
  state?: string
  nonce?: string
  code_challenge?: string
  code_challenge_method?: string
}

/** The reply to an approve/deny decision. */
export interface AuthorizeDecision {
  redirect_uri?: string
}

/**
 * GET /api/auth/open/device/code/{userCode}. `status` is the device status the
 * provider already resolved to a word: pending, approved, declined, expired.
 */
export interface DeviceCodeStatus {
  user_code: string
  client_id: string
  client_name: string
  client_slug: string
  picture?: CloudFileRef
  background?: CloudFileRef
  scopes: string[]
  status: 'pending' | 'approved' | 'declined' | 'expired'
  expires_at?: string
  expires_in: number
  interval: number
  verification_uri: string
}

/** POST /api/auth/qr/generate reply: the payload a phone scans, plus the
 *  challenge the web page polls and eventually exchanges. */
export interface QrChallengeCreated {
  qr_challenge_id: string
  auth_challenge_id: string
  qr_data: string
  expires_at?: string
  expires_in_seconds: number
}

/** GET /api/auth/qr/{id} reply. `status` is the QrLoginStatus ordinal. */
export interface QrChallengeStatus {
  qr_challenge_id: string
  auth_challenge_id: string
  status: number
  expires_at?: string
  approved_at?: string
  approved_device_id?: string
  device_name?: string
  platform: number
}

/**
 * A magic spell as `GET /api/spells/{word}` reports it. The secret word is
 * never serialized (`json:"-"` on the server), so the page can render what it
 * is and whose it is without holding a credential it could leak.
 */
export interface MagicSpell {
  id: string
  /** MagicSpellType ordinal: 3 password reset, 4 contact verification. */
  type: number
  expires_at?: string
  affected_at?: string
  meta: Record<string, unknown>
  account_id?: string
  account?: Account
  created_at?: string
  updated_at?: string
}

// ── Admin account subresources ──

/** One device as `GET /api/admin/accounts/:name/devices` reports it. */
export interface AdminDevice {
  id: string
  device_id: string
  device_name: string
  device_label?: string
  account_id: string
  platform: number
  category?: string
  trusted?: boolean
  created_at?: string
  updated_at?: string
  deleted_at?: string | null
  sessions: AuthSession[]
}

export interface NameHistoryEntry {
  id: string
  account_id: string
  name: string
  created_at?: string
  updated_at?: string
  deleted_at?: string | null
}

export interface SessionChallenge {
  challenge_id: string
  origin: string
  risk_score?: number
  risk_signals?: string[]
  step_total: number
  step_remain: number
  ip_address?: string
  user_agent?: string
  location?: GeoPoint
  device_id: string
  device_name?: string
  platform: number
  created_at?: string
  approved_at?: string
  declined_at?: string
  trail: Array<Record<string, unknown>>
}

// ── Admin account records ──

export interface AdminBadge {
  id: string
  type: string
  label?: string
  caption?: string
  meta?: Record<string, unknown>
  activated_at?: string
  expired_at?: string
  account_id: string
  created_at?: string
  updated_at?: string
}

export interface AdminBoardItem {
  id: string
  account_id: string
  order: number
  kind: number
  widget_key?: string
  custom_app_id?: string
  custom_app_widget_key?: string
  is_enabled: boolean
  payload: Record<string, unknown>
  created_at?: string
  updated_at?: string
}

export interface VerificationMark {
  type: number
  title?: string
  description?: string
  verified_by?: string
}

// ── Admin wellbeing ──

export interface WellbeingStats {
  calculated_at: string
  total_profiled_accounts: number
  active_users_last_day: number
  active_users_last_week: number
  active_users_last_month: number
  registered_users_last_day: number
  registered_users_last_week: number
  registered_users_last_month: number
}

export interface WellbeingActivity {
  calculated_at: string
  current_day_started_at: string
  daily_active_users: number
  weekly_active_users: number
  monthly_active_users: number
  previous_daily_active_users: number
  previous_weekly_active_users: number
  previous_monthly_active_users: number
  new_accounts_today: number
  new_accounts_this_week: number
  new_accounts_this_month: number
  total_profiled_accounts: number
}

// ── Admin realms ──

export interface AdminRealm {
  id: string
  slug: string
  name: string
  description: string
  is_community: boolean
  is_public: boolean
  verification?: VerificationMark
  picture?: CloudFileRef
  background?: CloudFileRef
  account_id: string
  boost_points: number | string
  boost_level: number
  resource_identifier: string
  created_at?: string
  updated_at?: string
}

export interface AdminRealmDetail {
  realm: AdminRealm
  member_count: number
  pending_invite_count: number
  label_count: number
  active_boost_contribution_count: number
}

export interface RealmMember {
  realm_id: string
  account_id: string
  nick?: string
  bio?: string
  label_id?: string
  experience: number
  level: number
  leveling_progress: number
  role: number
  joined_at?: string
  leave_at?: string
  created_at?: string
  account?: Account
}

// ── Tickets ──

/**
 * A support ticket with its full message thread. `type`, `status` and
 * `priority` are the server's numeric enums; labels live in the locale
 * catalogs. `resources` is a list of free-form links the ticket references.
 */
export interface Ticket {
  id: string
  title: string
  type: number
  status: number
  priority: number
  creator_id: string
  creator?: Account
  assignee_id?: string
  assignee?: Account
  resolved_at?: string
  messages: TicketMessage[]
  metadata: Record<string, unknown>
  resources?: (string | null)[]
  created_at?: string
  updated_at?: string
  deleted_at?: string
}

export interface TicketMessage {
  id: string
  ticket_id: string
  sender_id: string
  sender?: Account
  content: string
  files: CloudFileRef[]
  created_at?: string
  updated_at?: string
  deleted_at?: string
}

// ── Admin tickets ──

export interface OnCallAdmin {
  id: string
  account_id: string
  account?: Account
  created_at?: string
  updated_at?: string
}

// ── Admin progression ──

/**
 * An achievement or quest definition as the admin listing serializes it.
 * `trigger`, `schedule` and `reward` are free-form JSON schemas owned by the
 * progression service, so the console edits them as JSON.
 */
export interface ProgressionDefinition {
  id: string
  identifier: string
  title: string
  summary: string
  icon?: string
  series_identifier?: string
  series_title?: string
  series_order?: number
  sort_order: number
  hidden: boolean
  is_enabled: boolean
  is_seed_managed: boolean
  is_progress_enabled: boolean
  available_from?: string
  available_until?: string
  target_count: number
  trigger: Record<string, unknown>
  schedule?: Record<string, unknown>
  reward: Record<string, unknown>
  created_at?: string
  updated_at?: string
}

/** The POST/PUT body for one progression definition. */
export interface ProgressionUpsert {
  identifier: string
  title: string
  summary: string
  icon?: string | null
  series_identifier?: string | null
  series_title?: string | null
  series_order?: number | null
  sort_order: number
  hidden: boolean
  is_enabled?: boolean
  is_seed_managed?: boolean
  is_progress_enabled: boolean
  available_from?: string | null
  available_until?: string | null
  target_count: number
  trigger: Record<string, unknown>
  schedule?: Record<string, unknown> | null
  reward: Record<string, unknown>
}

// ── Admin wallet ──

export interface WalletProductSummary {
  key: string
  identifier: string
  display_name: string
  currency: string
  provider_mappings: Record<string, Record<string, number>>
}

export interface OrderItem {
  id: string
  order_id: string
  product_identifier: string
  quantity: number
  unit_price: number | string
  currency: string
  created_at?: string
}

/** The app that issued a checkout order, as the public order read returns it. */
export interface OrderApp {
  id: string
  slug: string
  name: string
  description?: string | null
  picture?: CloudFileRef | null
  background?: CloudFileRef | null
  verification?: VerificationMark
  payment_wallet_id?: string | null
  links?: {
    home_page?: string | null
    privacy_policy?: string | null
    terms_of_service?: string | null
  } | null
}

export interface OrderDeveloper {
  id: string
  publisher_id: string
  publisher_name?: string | null
}

export interface WalletOrder {
  id: string
  status: number
  currency: string
  remarks?: string
  app_identifier?: string
  product_identifier?: string
  meta?: unknown
  amount: number | string
  expired_at?: string
  payer_wallet_id?: string
  payee_wallet_id?: string
  transaction_id?: string
  created_at?: string
  updated_at?: string
  items?: OrderItem[]
  app?: OrderApp | null
  developer?: OrderDeveloper | null
  is_system_app?: boolean
}

// ── Account public keys (app.solian.id.keys) ──

/** An SSH key registered on the signed-in account. */
export interface SSHKey {
  id: string
  account_id: string
  label: string
  algorithm: string
  public_key: string
  fingerprint: string
  created_at?: string
  updated_at?: string
}

/** A PGP key registered on the signed-in account. */
export interface PGPKey {
  id: string
  account_id: string
  label: string
  algorithm: string
  public_key: string
  fingerprint: string
  key_id: string
  user_ids: string[]
  created_at?: string
  updated_at?: string
}

/** The anonymous listing returned by GET /api/accounts/{name}/keys. */
export interface AccountKeys {
  ssh: SSHKey[]
  pgp: PGPKey[]
}

// ── Wallet, Subscriptions & Payments (app.solian.wallet) ──

export interface WalletPocket {
  id: string
  currency: string
  amount: number | string
  held_amount: number | string
  available_amount: number | string
  wallet_id: string
  created_at?: string
  updated_at?: string
}

export interface Wallet {
  id: string
  name: string
  account_id?: string | null
  realm_id?: string | null
  is_primary: boolean
  is_default: boolean
  public_id?: string | null
  pockets: WalletPocket[]
  created_at?: string
  updated_at?: string
}

export interface WalletTransaction {
  id: string
  currency: string
  amount: number | string
  remarks?: string | null
  type: number
  status: number
  is_frozen: boolean
  require_confirmation: boolean
  frozen_at?: string | null
  expires_at?: string | null
  confirmed_at?: string | null
  payer_wallet_id?: string | null
  payer_wallet?: Wallet | null
  payee_wallet_id?: string | null
  payee_wallet?: Wallet | null
  created_at?: string
  updated_at?: string
}

export interface WalletCurrencySummary {
  currency: string
  income: number | string
  spending: number | string
  net: number | string
}

export interface WalletTransactionSummary {
  type: string
  currencies: Record<string, WalletCurrencySummary>
}

export interface WalletOverview {
  account_id: string
  start_date?: string | null
  end_date?: string | null
  summary: Record<string, WalletTransactionSummary>
  total_income: number | string
  total_spending: number | string
  net_total: number | string
}

export interface WalletStats {
  period_begin?: string | null
  period_end?: string | null
  total_transactions: number
  total_orders: number
  income_categories: Record<string, number | string>
  outgoing_categories: Record<string, number | string>
  total_income: number | string
  total_outgoing: number | string
  sum: number | string
}

export interface WalletExchangeOption {
  source_currency: string
  source_amount: number | string
  target_currency: string
  target_amount: number | string
}

export interface WalletTransferRequest {
  id: string
  status: number
  currency: string
  amount: number | string
  remark?: string | null
  freeze: boolean
  require_confirmation: boolean
  expires_at?: string | null
  fulfilled_at?: string | null
  payee_wallet_id: string
  payee_public_id?: string | null
  transaction_id?: string | null
}

export interface WalletFund {
  id: string
  currency: string
  total_amount: number | string
  remaining_amount?: number | string
  target_amount?: number | string
  collected_amount?: number | string
  amount_of_splits: number
  split_type: number
  status?: number
  is_raising: boolean
  is_open?: boolean
  message?: string | null
  expires_at?: string | null
  deadline_at?: string | null
  creator_id?: string
  created_at?: string
  updated_at?: string
}

export interface SubscriptionDefinition {
  id?: string
  identifier: string
  group_identifier?: string | null
  display_name: string
  currency: string
  base_price: number | string
  perk_level: number
  minimum_account_level?: number | null
  experience_multiplier?: number | string | null
  golden_point_reward?: number | null
  provider_mappings?: Record<string, string[]>
  app_identifier?: string | null
  created_at?: string
  updated_at?: string
}

export interface Subscription {
  id: string
  identifier: string
  group_identifier?: string | null
  account_id?: string
  is_active: boolean
  is_free_trial: boolean
  is_auto_renewal?: boolean
  is_testing?: boolean
  status: number
  payment_method: string
  base_price: number | string
  begun_at?: string | null
  ended_at?: string | null
  renewal_at?: string | null
  created_at?: string
  updated_at?: string
}

export interface BillingRecord {
  id: string
  provider: string
  external_id: string
  correlation_id?: string | null
  provider_reference_id?: string | null
  product_identifier?: string | null
  account_identifier?: string | null
  begun_at?: string | null
  duration: string
  is_testing: boolean
  created_at?: string
  updated_at?: string
  orders?: WalletOrder[]
  subscriptions?: Subscription[]
}

export interface SubscriptionGift {
  id: string
  gift_code: string
  subscription_identifier: string
  status: number
  message?: string | null
  sender_id?: string
  recipient_id?: string | null
  redeemed_by_id?: string | null
  redeemed_at?: string | null
  expires_at?: string | null
  created_at?: string
  updated_at?: string
}

export interface GiftCheckResponse {
  gift_code: string
  subscription_identifier: string
  can_redeem: boolean
  error: string
  message?: string | null
}

// ── Account Status (statusctl) ──

export interface AccountStatus {
  id?: string
  attitude: number
  type: number
  is_automated: boolean
  label?: string | null
  symbol?: string | null
  app_identifier?: string | null
  icon_id?: string | null
  background_id?: string | null
  meta?: Record<string, unknown>
  cleared_at?: string | null
  created_at?: string
  updated_at?: string
}

// ── Account Records & Progression (app.solian.id.accountrecords / progression) ──

export interface ExperienceRecord {
  id: string
  reason_type: string
  reason: string
  delta: number
  bonus_multiplier: number
  account_id: string
  created_at?: string
}

export interface SocialCreditRecord {
  id: string
  reason_type: string
  reason: string
  delta: number
  status: number
  expired_at?: string | null
  account_id: string
  created_at?: string
}

export interface ProgressionGrant {
  id: string
  account_id: string
  definition_type: string
  definition_identifier: string
  definition_title: string
  reward_token: string
  period_key?: string | null
  reward: {
    experience: number
    source_points: number
    source_points_currency?: string
  }
  created_at?: string
}

export interface UserProgressionItem {
  definition: ProgressionDefinition
  progress?: number
  completed?: boolean
  completed_at?: string | null
}

// ── Account Events (app.solian.id.accountevents) ──

export interface CheckInStatus {
  checked_in_today?: boolean
  checked_in?: boolean
  streak?: number
  current_streak?: number
  longest_streak?: number
  total_check_ins?: number
  last_check_in_at?: string | null
  [key: string]: unknown
}

export interface CalendarEvent {
  id: string
  title: string
  description?: string | null
  start_at?: string
  end_at?: string | null
  all_day?: boolean
  tags?: string[]
  visibility?: number
  color?: string | null
  created_at?: string
  updated_at?: string
  [key: string]: unknown
}

export interface NotableDay {
  id: string
  title?: string
  name?: string
  description?: string | null
  date?: string
  month?: number
  day?: number
  category?: string
  created_at?: string
  updated_at?: string
  [key: string]: unknown
}

export interface FortuneSaying {
  content: string
  source: string
  language: string
}

// ── Realms (app.solian.id.realm) ──

export interface RealmQuota {
  owned?: number
  limit?: number
  max?: number
  can_create?: boolean
  [key: string]: unknown
}

export interface RealmInvite {
  id?: string
  slug?: string
  realm_id?: string
  realm?: AdminRealm
  inviter?: Account
  created_at?: string
  [key: string]: unknown
}

export interface RealmLabel {
  id: string
  name: string
  color?: string | null
  description?: string | null
  created_at?: string
}

/** One (key, effect) permission statement. Effect is allow or deny. */
export interface RealmPermissionGrant {
  key: string
  effect: 'allow' | 'deny'
}

/** The grant set attached to one base role tier. */
export interface RealmRoleGrants {
  role_level: number
  grants: RealmPermissionGrant[]
}

/** The grant set attached to one account, overriding its role tier. */
export interface RealmUserGrants {
  account_id: string
  grants: RealmPermissionGrant[]
}

/** The grant set attached to one member group. */
export interface RealmGroupGrants {
  group_id: string
  grants: RealmPermissionGrant[]
}

/** The resolved permission map for the signed-in member. */
export interface RealmEffectivePermissions {
  realm_id: string
  account_id: string
  permissions: Record<string, boolean>
}

/** One realm member group; member_count is computed on read. */
export interface RealmGroup {
  id: string
  realm_id: string
  name: string
  description?: string | null
  parent_id?: string | null
  member_count: number
  created_at?: string
  updated_at?: string
}

/** One group membership row, hydrated with the account. */
export interface RealmGroupMember {
  group_id: string
  account_id: string
  joined_at?: string
  account?: Account
}

// ── NFC (app.solian.id.nfc) ──

export interface NfcTag {
  id: string
  uid?: string
  tag_uid?: string
  label?: string | null
  name?: string | null
  action?: string | null
  payload?: string | null
  is_locked?: boolean
  locked?: boolean
  account_id?: string | null
  created_at?: string
  updated_at?: string
  [key: string]: unknown
}

// ── Purchases (app.solian.id.purchases) ──

export interface AffiliationSpell {
  id: string
  spell: string
  type: number
  expires_at?: string | null
  affected_at?: string | null
  meta?: Record<string, unknown>
  account_id?: string | null
  created_at?: string
  updated_at?: string
}

export interface NameChangeCardStatus {
  available?: number
  count?: number
  cards?: Array<Record<string, unknown>>
  [key: string]: unknown
}

// ── Rewind (app.solian.id.rewind) ──

export interface RewindEntry {
  id?: string
  year: number
  code?: string
  is_public?: boolean
  summary?: Record<string, unknown>
  created_at?: string
  [key: string]: unknown
}

// ── Domain Trust (app.solian.id.domaintrust) ──

export interface DomainBlock {
  id: string
  domain: string
  pattern?: string
  reason?: string | null
  severity?: number
  action?: string | number
  is_active?: boolean
  expires_at?: string | null
  created_at?: string
  updated_at?: string
  [key: string]: unknown
}

export interface DomainValidationMetric {
  id?: string
  domain: string
  total_checks?: number
  blocked_count?: number
  allowed_count?: number
  last_checked_at?: string | null
  [key: string]: unknown
}

// ── IP Check (app.solian.id.ipcheck) ──

export interface GeoResponse {
  city?: string | null
  country?: string | null
  country_code?: string | null
  subdivision?: string | null
  subdivision_code?: string | null
  continent_code?: string | null
  time_zone?: string | null
  latitude?: number | null
  longitude?: number | null
}

export interface IpCheckResponse {
  client_ip?: string | null
  remote_ip?: string | null
  x_forwarded_for?: string | null
  x_forwarded_proto?: string | null
  x_forwarded_host?: string | null
  x_real_ip?: string | null
  cf_connecting_ip?: string | null
  geo?: GeoResponse | null
  headers?: string | null
}
