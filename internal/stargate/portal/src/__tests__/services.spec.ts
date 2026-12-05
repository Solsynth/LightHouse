import { afterEach, describe, expect, it, vi } from 'vitest'

async function loadServices() {
  return import('@/lib/services')
}

function stubEmptyOverrides() {
  for (const key of [
    'VITE_SOLIAN_API_URL',
    'VITE_STARGATE_API_URL',
    'VITE_BLADE_URL',
    'VITE_SNFS_API_URL',
    'VITE_METOER_API_URL',
    'VITE_SPHERE_API_URL',
    'VITE_PULSAR_API_URL',
    'VITE_MESSAGER_API_URL',
  ]) {
    vi.stubEnv(key, '')
  }
}

afterEach(() => {
  vi.unstubAllEnvs()
  vi.resetModules()
})

describe('service endpoints', () => {
  it('derives every service base from the fleet gateway', async () => {
    stubEmptyOverrides()
    vi.stubEnv('VITE_SOLIAN_API_URL', 'https://api.example')
    const { getServiceOrigin } = await loadServices()

    expect(getServiceOrigin('stargate')).toBe('https://api.example/stargate')
    expect(getServiceOrigin('blade')).toBe('https://api.example')
    expect(getServiceOrigin('filesystem')).toBe('https://api.example/drive')
    expect(getServiceOrigin('metoer')).toBe('https://api.example/metoer')
    expect(getServiceOrigin('sphere')).toBe('https://api.example/sphere')
    expect(getServiceOrigin('pulsar')).toBe('https://api.example/pulsar')
    expect(getServiceOrigin('messager')).toBe('https://api.example/messager')
  })

  it('appends service paths without an extra /api', async () => {
    stubEmptyOverrides()
    vi.stubEnv('VITE_SOLIAN_API_URL', 'https://api.example/')
    const { serviceEndpoint } = await loadServices()

    expect(serviceEndpoint('sphere', '/admin/stats')).toBe('https://api.example/sphere/admin/stats')
    expect(serviceEndpoint('filesystem', '/admin/storage/config')).toBe(
      'https://api.example/drive/admin/storage/config',
    )
    expect(serviceEndpoint('blade', '/meta')).toBe('https://api.example/meta')
  })

  it('prefers explicit service base overrides', async () => {
    stubEmptyOverrides()
    vi.stubEnv('VITE_SOLIAN_API_URL', 'https://api.example')
    vi.stubEnv('VITE_SPHERE_API_URL', 'https://sphere.example/')
    const { getServiceOrigin } = await loadServices()

    expect(getServiceOrigin('sphere')).toBe('https://sphere.example')
  })

  it('treats the drive env as an origin and adds /drive', async () => {
    stubEmptyOverrides()
    vi.stubEnv('VITE_SNFS_API_URL', 'https://drive.example')
    const { getServiceOrigin } = await loadServices()

    expect(getServiceOrigin('filesystem')).toBe('https://drive.example/drive')
  })

  it('probes health through the gateway with Blade service names', async () => {
    stubEmptyOverrides()
    vi.stubEnv('VITE_SOLIAN_API_URL', 'https://api.example')
    const { serviceHealthUrl } = await loadServices()

    expect(serviceHealthUrl('blade')).toBe('https://api.example/health')
    expect(serviceHealthUrl('stargate')).toBe('https://api.example/health/stargate')
    expect(serviceHealthUrl('filesystem')).toBe('https://api.example/health/drive')
  })

  it('falls back to same-origin relative URLs without a fleet origin', async () => {
    stubEmptyOverrides()
    const { getServiceOrigin, serviceEndpoint } = await loadServices()

    expect(getServiceOrigin('sphere')).toBe('')
    expect(serviceEndpoint('sphere', '/admin/stats')).toBe('/api/admin/stats')
    expect(serviceEndpoint('blade', '/meta', true)).toBe('/meta')
  })
})
