import { StargateError } from './client'
import type { Query } from './client'
import { serviceEndpoint, serviceHealthUrl, type SolarServiceId } from '@/lib/services'

interface ServiceRequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'
  body?: unknown
  query?: Query
  rootRelative?: boolean
}

async function serviceRequest<T>(
  service: SolarServiceId,
  path: string,
  options: ServiceRequestOptions = {},
): Promise<T> {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(options.query ?? {})) {
    if (value === undefined || value === '') continue
    if (Array.isArray(value)) {
      for (const entry of value) params.append(key, String(entry))
      continue
    }
    params.set(key, String(value))
  }
  const base = serviceEndpoint(service, path, options.rootRelative)
  const url = params.size ? `${base}?${params.toString()}` : base

  const headers: Record<string, string> = { Accept: 'application/json' }
  if (options.body !== undefined) headers['Content-Type'] = 'application/json'

  const response = await fetch(url, {
    method: options.method ?? 'GET',
    headers,
    credentials: 'include',
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
  })

  if (!response.ok) {
    let message = response.statusText || `HTTP ${response.status}`
    let code = `HTTP_${response.status}`
    try {
      const err = (await response.json()) as { code?: string; message?: string; error?: string }
      code = err.code ?? err.error ?? code
      message = err.message ?? message
    } catch {}
    throw new StargateError({ code, message, status: response.status })
  }

  if (response.status === 204) return undefined as T
  const text = await response.text()
  if (!text) return undefined as T
  return JSON.parse(text) as T
}

export async function probeServiceHealth(
  service: SolarServiceId,
): Promise<{ ok: boolean; status: number; latencyMs: number; detail?: unknown }> {
  const start = performance.now()
  try {
    const url = serviceHealthUrl(service)
    const response = await fetch(url, { credentials: 'include' })
    const latencyMs = Math.round(performance.now() - start)
    let detail: unknown
    try {
      const text = await response.text()
      detail = text ? JSON.parse(text) : undefined
    } catch {}
    return { ok: response.ok, status: response.status, latencyMs, detail }
  } catch {
    return { ok: false, status: 0, latencyMs: Math.round(performance.now() - start) }
  }
}

// ── Blade (Gateway) ──

export const bladeApi = {
  health: () => serviceRequest<Record<string, unknown>>('blade', '/health', { rootRelative: true }),
  routes: () =>
    serviceRequest<unknown>('blade', '/.well-known/routes', { rootRelative: true }),
  meta: () => serviceRequest<Record<string, unknown>>('blade', '/meta', { rootRelative: true }),
  siteConfig: () =>
    serviceRequest<Record<string, unknown>>('blade', '/config/site', { rootRelative: true }),
  wsSummary: () =>
    serviceRequest<Record<string, unknown>>('blade', '/debug/ws/summary', { rootRelative: true }),
  wsConnections: () =>
    serviceRequest<unknown>('blade', '/debug/ws/connections', { rootRelative: true }),
  relays: () => serviceRequest<unknown>('blade', '/relays', { rootRelative: true }),
  deregisterRelay: (id: string) =>
    serviceRequest<void>('blade', `/relays/${encodeURIComponent(id)}`, {
      method: 'DELETE',
      rootRelative: true,
    }),
}

// ── Filesystem / SnFS ──

export const snfsAdminApi = {
  storageConfig: () => serviceRequest<unknown>('filesystem', '/admin/storage/config'),
  updateStorageConfig: (poolId: string, body: Record<string, unknown>) =>
    serviceRequest<unknown>('filesystem', `/admin/storage/config/${encodeURIComponent(poolId)}`, {
      method: 'PATCH',
      body,
    }),
  storageStatus: () => serviceRequest<unknown>('filesystem', '/admin/storage/status'),
  storageHealth: () => serviceRequest<unknown>('filesystem', '/admin/storage/health'),
  storageStats: () => serviceRequest<unknown>('filesystem', '/admin/storage/stats'),
  storageFailures: () => serviceRequest<unknown>('filesystem', '/admin/storage/failures'),
  createPoolMigration: (body: Record<string, unknown>) =>
    serviceRequest<unknown>('filesystem', '/admin/storage/pool-migrations', {
      method: 'POST',
      body,
    }),
  triggerUploadGc: () =>
    serviceRequest<unknown>('filesystem', '/admin/uploads/gc', { method: 'POST' }),
  reanalysisCandidates: () =>
    serviceRequest<unknown>('filesystem', '/admin/reanalysis/candidates'),
  runReanalysis: (body: Record<string, unknown> = {}) =>
    serviceRequest<unknown>('filesystem', '/admin/reanalysis/run', { method: 'POST', body }),
}

// ── Metoer (Ring) ──

export const metoerAdminApi = {
  stats: () => serviceRequest<Record<string, unknown>>('metoer', '/admin/stats'),
  emailDeliveryOverview: () =>
    serviceRequest<Record<string, unknown>>('metoer', '/admin/delivery-observability/emails'),
  emailPlans: (query: Query = {}) =>
    serviceRequest<unknown[]>('metoer', '/admin/email-plans', { query }),
  createEmailPlan: (body: Record<string, unknown>) =>
    serviceRequest<unknown>('metoer', '/admin/email-plans', { method: 'POST', body }),
}

// ── Sphere ──

export const sphereAdminApi = {
  stats: () => serviceRequest<Record<string, unknown>>('sphere', '/admin/stats'),
  posts: (query: Query = {}) =>
    serviceRequest<Array<Record<string, unknown>>>('sphere', '/admin/posts', { query }),
  lockPost: (id: string) =>
    serviceRequest<unknown>('sphere', `/admin/posts/${encodeURIComponent(id)}/lock`, {
      method: 'POST',
    }),
  unlockPost: (id: string) =>
    serviceRequest<unknown>('sphere', `/admin/posts/${encodeURIComponent(id)}/lock`, {
      method: 'DELETE',
    }),
  shadowbanPost: (id: string) =>
    serviceRequest<unknown>('sphere', `/admin/posts/${encodeURIComponent(id)}/shadowban`, {
      method: 'POST',
    }),
  unshadowbanPost: (id: string) =>
    serviceRequest<unknown>('sphere', `/admin/posts/${encodeURIComponent(id)}/shadowban`, {
      method: 'DELETE',
    }),
  deletePost: (id: string) =>
    serviceRequest<void>('sphere', `/admin/posts/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  tags: () => serviceRequest<Array<Record<string, unknown>>>('sphere', '/admin/tags'),
  createTag: (body: Record<string, unknown>) =>
    serviceRequest<unknown>('sphere', '/admin/tags', { method: 'POST', body }),
  deleteTag: (slug: string) =>
    serviceRequest<void>('sphere', `/admin/tags/${encodeURIComponent(slug)}`, {
      method: 'DELETE',
    }),
  categories: () => serviceRequest<Array<Record<string, unknown>>>('sphere', '/admin/categories'),
  publishers: (query: Query = {}) =>
    serviceRequest<Array<Record<string, unknown>>>('sphere', '/admin/publishers', { query }),
  shadowbanPublisher: (name: string) =>
    serviceRequest<unknown>('sphere', `/admin/publishers/${encodeURIComponent(name)}/shadowban`, {
      method: 'POST',
    }),
  unshadowbanPublisher: (name: string) =>
    serviceRequest<unknown>('sphere', `/admin/publishers/${encodeURIComponent(name)}/shadowban`, {
      method: 'DELETE',
    }),
  deletePublisher: (name: string) =>
    serviceRequest<void>('sphere', `/admin/publishers/${encodeURIComponent(name)}`, {
      method: 'DELETE',
    }),
  fediverseRules: () =>
    serviceRequest<Array<Record<string, unknown>>>('sphere', '/fediverse/moderation/rules'),
  createFediverseRule: (body: Record<string, unknown>) =>
    serviceRequest<unknown>('sphere', '/fediverse/moderation/rules', { method: 'POST', body }),
  toggleFediverseRule: (id: string) =>
    serviceRequest<unknown>(
      'sphere',
      `/fediverse/moderation/rules/${encodeURIComponent(id)}/toggle`,
      { method: 'POST' },
    ),
  deleteFediverseRule: (id: string) =>
    serviceRequest<void>('sphere', `/fediverse/moderation/rules/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  fediverseKeyStats: () =>
    serviceRequest<Record<string, unknown>>('sphere', '/admin/fediverse/keys/stats'),
  invalidateScrapCache: () =>
    serviceRequest<void>('sphere', '/scrap/cache/all', { method: 'DELETE' }),
}

// ── Pulsar & Messager ──

export const pulsarAdminApi = {
  searchMetadata: (query: string) =>
    serviceRequest<unknown>('pulsar', '/metadata/search', { query: { query } }),
  reviewStats: () => serviceRequest<Record<string, unknown>>('pulsar', '/reviews/stats'),
  activityStats: () => serviceRequest<Record<string, unknown>>('pulsar', '/stats'),
}

export const messagerAdminApi = {
  chatSummary: () => serviceRequest<Record<string, unknown>>('messager', '/chat/summary'),
  totalUnread: () => serviceRequest<Record<string, unknown>>('messager', '/chat/unread'),
}
