import { translate } from '@/lib/i18n'

export type ErrorFields = Record<string, string[]>

interface ApiErrorBody {
  code?: string
  message?: string
  error?: string
  detail?: string
  errors?: ErrorFields
  /** The prepared upload path cannot serve this pool; retry the proxy route. */
  use_proxied_upload?: boolean
}

/** A typed failure from the DysonFS API. */
export class DriveError extends Error {
  readonly status: number
  readonly code: string
  readonly detail?: string
  readonly fields?: ErrorFields
  /** The API explicitly asks the client to use the proxied upload endpoint. */
  readonly useProxiedUpload: boolean

  constructor(
    status: number,
    message: string,
    code?: string,
    detail?: string,
    fields?: ErrorFields,
    useProxiedUpload = false,
  ) {
    super(message)
    this.name = 'DriveError'
    this.status = status
    this.code = code ?? `HTTP_${status}`
    this.detail = detail
    this.fields = fields
    this.useProxiedUpload = useProxiedUpload
  }

  get isUnauthenticated(): boolean {
    return this.status === 401
  }

  get isForbidden(): boolean {
    return this.status === 403
  }

  get isNotFound(): boolean {
    return this.status === 404
  }
}

type Method = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'

export type QueryValue = string | number | boolean | null | undefined

export interface RequestOptions {
  method?: Method
  body?: unknown
  query?: Record<string, QueryValue>
  signal?: AbortSignal
  headers?: Record<string, string>
}

export interface Page<T> {
  items: T[]
  total: number
}

let unauthorizedHandler: (() => void) | null = null

/** Installed by the session store so every 401 lands in one place. */
export function onUnauthorized(handler: () => void) {
  unauthorizedHandler = handler
}

/** Lets request paths outside `request()` (XHR uploads) raise the same signal. */
export function raiseUnauthorized() {
  unauthorizedHandler?.()
}

/**
 * The runtime API base the master injects into index.html. Empty keeps the
 * same-origin `/api`; production can point it at Blade's gateway so console
 * traffic takes the edge without rebuilding the SPA.
 */
interface RuntimeConfig {
  apiBase?: string
}

function runtimeConfig(): RuntimeConfig {
  if (typeof window === 'undefined') return {}
  return (window as Window & { __SNFS_CONFIG__?: RuntimeConfig }).__SNFS_CONFIG__ ?? {}
}

/** The configured API prefix, without a trailing slash. Empty means `/api`. */
export function apiBase(): string {
  return (runtimeConfig().apiBase ?? '').trim().replace(/\/+$/, '')
}

/**
 * Credentials follow the API base: a cross-origin gateway needs `include` for
 * the session cookie, while same-origin keeps the browser's stricter default.
 */
export function requestCredentials(): RequestCredentials {
  const base = apiBase()
  if (!base) return 'same-origin'
  try {
    return new URL(base, window.location.origin).origin === window.location.origin
      ? 'same-origin'
      : 'include'
  } catch {
    // A malformed absolute base is still treated as remote so the cookie is
    // not silently dropped; fetch will surface the bad URL.
    return base.startsWith('//') || /^[a-z][a-z0-9+.-]*:/i.test(base) ? 'include' : 'same-origin'
  }
}

export function buildUrl(path: string, query?: Record<string, QueryValue>): string {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query ?? {})) {
    if (value === undefined || value === null || value === '') continue
    params.set(key, String(value))
  }
  const suffix = params.size ? `?${params.toString()}` : ''
  const base = apiBase() || '/api'
  return `${base}${path}${suffix}`
}

async function readJson<T>(response: Response): Promise<T> {
  if (response.status === 204) return undefined as T
  const text = await response.text()
  if (!text) return undefined as T
  return JSON.parse(text) as T
}

async function parseError(response: Response): Promise<DriveError> {
  const fallback = new DriveError(
    response.status,
    response.statusText || translate('apiError.noAnswer'),
  )
  try {
    const payload = (await response.json()) as ApiErrorBody
    const message =
      payload.message ||
      (typeof payload.error === 'string' ? payload.error : '') ||
      fallback.message
    return new DriveError(
      response.status,
      message,
      payload.code,
      payload.detail,
      payload.errors,
      payload.use_proxied_upload === true,
    )
  } catch {
    return fallback
  }
}

async function send(url: string, init: RequestInit): Promise<Response> {
  let response: Response
  try {
    response = await fetch(url, init)
  } catch (caught) {
    if (caught instanceof DOMException && caught.name === 'AbortError') throw caught
    throw new DriveError(0, translate('apiError.unreachable'))
  }
  if (response.ok) return response

  const error = await parseError(response)
  if (error.status === 401) unauthorizedHandler?.()
  throw error
}

/**
 * A bearer token the current page sends instead of relying on the cookie.
 *
 * The drive's own console never sets this: its session is an HttpOnly cookie
 * on the same origin. A picker framed by another app cannot receive that
 * cookie (it is `SameSite=Lax`), so the host hands the frame a token through
 * `postMessage` and the frame sends it here. Nothing puts a token in a URL.
 */
let bearerToken: string | null = null

export function setAuthToken(token: string | null) {
  bearerToken = token && token.trim() ? token.trim() : null
}

export function authHeaders(): Record<string, string> {
  return bearerToken ? { Authorization: `Bearer ${bearerToken}` } : {}
}

/** Sends one request to DysonFS. The session travels in an HttpOnly cookie. */
export async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = {
    Accept: 'application/json',
    ...authHeaders(),
    ...options.headers,
  }
  if (options.body !== undefined) headers['Content-Type'] = 'application/json'

  const response = await send(buildUrl(path, options.query), {
    method: options.method ?? 'GET',
    headers,
    credentials: requestCredentials(),
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
    signal: options.signal,
  })

  return readJson<T>(response)
}

/**
 * Sends a raw body with its own media type. File content is bytes, not JSON:
 * the shared `request` path would stringify it and label it `application/json`,
 * which the content endpoint would store as the file's payload.
 */
export async function requestContent<T>(
  path: string,
  body: BodyInit,
  contentType: string,
  options: RequestOptions = {},
): Promise<T> {
  const headers: Record<string, string> = {
    Accept: 'application/json',
    'Content-Type': contentType,
    ...authHeaders(),
    ...options.headers,
  }

  const response = await send(buildUrl(path, options.query), {
    method: options.method ?? 'PUT',
    headers,
    credentials: requestCredentials(),
    body,
    signal: options.signal,
  })

  return readJson<T>(response)
}

/** Reads a list plus the X-Total count the server sets for pagination. */
export async function requestPage<T>(
  path: string,
  query?: Record<string, QueryValue>,
  signal?: AbortSignal,
): Promise<Page<T>> {
  const response = await send(buildUrl(path, query), {
    headers: { Accept: 'application/json', ...authHeaders() },
    credentials: requestCredentials(),
    signal,
  })
  const items = (await readJson<T[] | null>(response)) ?? []
  return { items, total: Number(response.headers.get('X-Total') ?? items.length) }
}
