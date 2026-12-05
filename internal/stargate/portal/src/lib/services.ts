export type SolarServiceId =
  | 'stargate'
  | 'blade'
  | 'filesystem'
  | 'metoer'
  | 'sphere'
  | 'pulsar'
  | 'messager'

export interface SolarServiceMeta {
  id: SolarServiceId
  name: string
  role: string
  defaultUrl: string
  apiPrefix: string
}

const STORAGE_KEY = 'solarpass.portal.service-urls'

export const SOLAR_SERVICES: SolarServiceMeta[] = [
  {
    id: 'stargate',
    name: 'Stargate',
    role: 'Identity, accounts, permissions, wallet, realms & tickets',
    defaultUrl: (import.meta.env.VITE_STARGATE_API_URL || '').trim(),
    apiPrefix: '',
  },
  {
    id: 'blade',
    name: 'Blade',
    role: 'API gateway, route registry, WebSocket debug & relays',
    defaultUrl: (import.meta.env.VITE_BLADE_URL || '').trim(),
    apiPrefix: '',
  },
  {
    id: 'filesystem',
    name: 'Filesystem (SnFS)',
    role: 'Storage pools, upload GC & metadata reanalysis',
    defaultUrl: (import.meta.env.VITE_SNFS_API_URL || 'https://api.solian.app').trim(),
    apiPrefix: '/api',
  },
  {
    id: 'metoer',
    name: 'Metoer (Ring)',
    role: 'Email plans, push delivery observability & stats',
    defaultUrl: (import.meta.env.VITE_METOER_API_URL || '').trim(),
    apiPrefix: '/api',
  },
  {
    id: 'sphere',
    name: 'Sphere',
    role: 'Posts, publishers, taxonomy, Fediverse moderation & link cache',
    defaultUrl: (import.meta.env.VITE_SPHERE_API_URL || '').trim(),
    apiPrefix: '/api',
  },
  {
    id: 'pulsar',
    name: 'Pulsar',
    role: 'Media metadata, reviews & listening activities',
    defaultUrl: (import.meta.env.VITE_PULSAR_API_URL || '').trim(),
    apiPrefix: '/api',
  },
  {
    id: 'messager',
    name: 'Messager',
    role: 'Chat rooms, messages & unread summaries',
    defaultUrl: (import.meta.env.VITE_MESSAGER_API_URL || '').trim(),
    apiPrefix: '/api',
  },
]

function readOverrides(): Partial<Record<SolarServiceId, string>> {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    return raw ? (JSON.parse(raw) as Partial<Record<SolarServiceId, string>>) : {}
  } catch {
    return {}
  }
}

export function getServiceOrigin(id: SolarServiceId): string {
  const overrides = readOverrides()
  const override = overrides[id]
  if (typeof override === 'string' && override.trim()) {
    return override.trim().replace(/\/+$/, '')
  }
  const meta = SOLAR_SERVICES.find((s) => s.id === id)
  const configured = (meta?.defaultUrl || '').replace(/\/+$/, '')
  if (configured) return configured
  if (
    id === 'stargate' &&
    typeof window !== 'undefined' &&
    window.location.hostname !== 'localhost' &&
    window.location.hostname !== '127.0.0.1' &&
    window.location.hostname.endsWith('.solian.app')
  ) {
    return 'https://api.solian.app/stargate'
  }
  return ''
}

export function setServiceOrigin(id: SolarServiceId, origin: string): void {
  const overrides = readOverrides()
  const cleaned = origin.trim().replace(/\/+$/, '')
  if (cleaned) overrides[id] = cleaned
  else delete overrides[id]
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(overrides))
  } catch {}
}

export function serviceEndpoint(id: SolarServiceId, path: string, rootRelative = false): string {
  const meta = SOLAR_SERVICES.find((s) => s.id === id)
  const origin = getServiceOrigin(id)
  const cleanPath = path.startsWith('/') ? path : `/${path}`
  const prefix = rootRelative ? '' : meta?.apiPrefix ?? '/api'
  if (!origin) return `${prefix}${cleanPath}`
  if (prefix && origin.endsWith(prefix)) return `${origin}${cleanPath}`
  return `${origin}${prefix}${cleanPath}`
}
