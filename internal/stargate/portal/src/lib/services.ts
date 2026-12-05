export type SolarServiceId = 'stargate' | 'blade' | 'filesystem' | 'metoer' | 'sphere' | 'pulsar'

interface SolarServiceMeta {
  id: SolarServiceId
  /** Public path on the fleet API host (empty for Blade, which is the root). */
  path: string
  /** Prefix used when no fleet origin is resolved (same-origin development). */
  localPrefix: string
  /** Full base URL override from the build environment. */
  override: string
}

function envBase(value: string | undefined): string {
  return (value || '').trim().replace(/\/+$/, '')
}

/** Fleet API origin from the build environment, e.g. `https://api.solian.app`. */
const FLEET_API_OVERRIDE = envBase(import.meta.env.VITE_SOLIAN_API_URL)

/** The drive env var is an origin, not a service base; its public prefix is /drive. */
const SNFS_ORIGIN = envBase(import.meta.env.VITE_SNFS_API_URL)

const SOLAR_SERVICES: SolarServiceMeta[] = [
  {
    id: 'stargate',
    path: '/stargate',
    localPrefix: '',
    override: envBase(import.meta.env.VITE_STARGATE_API_URL),
  },
  {
    id: 'blade',
    path: '',
    localPrefix: '',
    override: envBase(import.meta.env.VITE_BLADE_URL),
  },
  {
    id: 'filesystem',
    path: '/drive',
    localPrefix: '/api',
    override: SNFS_ORIGIN ? `${SNFS_ORIGIN}/drive` : '',
  },
  {
    id: 'metoer',
    path: '/metoer',
    localPrefix: '/api',
    override: envBase(import.meta.env.VITE_METOER_API_URL),
  },
  {
    id: 'sphere',
    path: '/sphere',
    localPrefix: '/api',
    override: envBase(import.meta.env.VITE_SPHERE_API_URL),
  },
  {
    id: 'pulsar',
    path: '/pulsar',
    localPrefix: '/api',
    override: envBase(import.meta.env.VITE_PULSAR_API_URL),
  },
]

function isFleetHost(hostname: string): boolean {
  return hostname === 'solian.app' || hostname.endsWith('.solian.app')
}

/**
 * Origin that fronts every Solar Network service. Set `VITE_SOLIAN_API_URL`
 * for a self-hosted fleet; otherwise solian.app deployments use the public
 * gateway and development falls back to same-origin relative URLs.
 */
export function fleetApiOrigin(): string {
  if (FLEET_API_OVERRIDE) return FLEET_API_OVERRIDE
  if (typeof window === 'undefined') return ''
  return isFleetHost(window.location.hostname) ? 'https://api.solian.app' : ''
}

/**
 * Base URL for a service's API. Explicit environment values win; otherwise
 * the fleet gateway exposes every service at `api.solian.app/<service name>`.
 */
export function getServiceOrigin(id: SolarServiceId): string {
  const meta = SOLAR_SERVICES.find((s) => s.id === id)
  if (!meta) return ''
  if (meta.override) return meta.override
  const fleet = fleetApiOrigin()
  return fleet ? `${fleet}${meta.path}` : ''
}

export function serviceEndpoint(id: SolarServiceId, path: string, rootRelative = false): string {
  const meta = SOLAR_SERVICES.find((s) => s.id === id)
  const origin = getServiceOrigin(id)
  const cleanPath = path.startsWith('/') ? path : `/${path}`
  if (origin) return `${origin}${cleanPath}`
  const prefix = rootRelative ? '' : (meta?.localPrefix ?? '/api')
  return `${prefix}${cleanPath}`
}
