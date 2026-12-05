import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import router from '@/router/index'

describe('admin router gating', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('redirects signed-out visitors to sign-in', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<() => Promise<Response>>(async () => new Response(null, { status: 401 })),
    )

    await router.push('/admin')
    expect(router.currentRoute.value.name).toBe('sign-in')
  })

  it('sends non-superuser sessions to access-denied', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<(input: RequestInfo | URL) => Promise<Response>>(async (input) => {
        const url = String(input)
        if (url.includes('/api/modules')) {
          return new Response(
            JSON.stringify({ enabled: ['app.solian.admin'], capabilities: [] }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          )
        }
        return new Response(
          JSON.stringify({ id: 'u1', name: 'alice', is_superuser: false }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }),
    )

    await router.push('/admin/wallet')
    expect(router.currentRoute.value.name).toBe('access-denied')
  })
})
