import { afterEach, describe, expect, it } from 'vitest'

import { apiBase, buildUrl, requestCredentials } from '@/lib/api/client'

type RuntimeWindow = Window & { __SNFS_CONFIG__?: { apiBase?: string } }

function setRuntimeBase(base: string | undefined) {
  const target = window as RuntimeWindow
  if (base === undefined) delete target.__SNFS_CONFIG__
  else target.__SNFS_CONFIG__ = { apiBase: base }
}

afterEach(() => setRuntimeBase(undefined))

describe('API base', () => {
  it('defaults to same-origin /api', () => {
    expect(apiBase()).toBe('')
    expect(buildUrl('/files/one', { original: 1 })).toBe('/api/files/one?original=1')
    expect(requestCredentials()).toBe('same-origin')
  })

  it('takes the gateway API prefix from the server-injected config', () => {
    setRuntimeBase('https://blade.example/drive/api/')
    expect(apiBase()).toBe('https://blade.example/drive/api')
    expect(buildUrl('/files/one')).toBe('https://blade.example/drive/api/files/one')
    expect(requestCredentials()).toBe('include')
  })

  it('keeps a same-origin path prefix', () => {
    setRuntimeBase('/drive/api/')
    expect(buildUrl('/files/one')).toBe('/drive/api/files/one')
    expect(requestCredentials()).toBe('same-origin')
  })
})
