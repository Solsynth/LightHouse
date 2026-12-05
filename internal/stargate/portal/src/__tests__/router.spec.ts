import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import router, { externalSignInUrl } from '@/router/index'

describe('portal router gating', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    sessionStorage.clear()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('redirects signed-out visitors to id.solian.app/sign-in with redirectUri', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<() => Promise<Response>>(async () => new Response(null, { status: 401 })),
    )
    const assign = vi.fn<(url: string) => void>()
    vi.stubGlobal('location', { ...window.location, origin: 'https://adm.solian.app', assign })

    await router.push('/admin')
    expect(assign).toHaveBeenCalledWith(externalSignInUrl('/admin'))
  })

  it('does not loop back to id.solian.app when session load fails', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<() => Promise<Response>>(async () => new Response(null, { status: 500 })),
    )
    const assign = vi.fn<(url: string) => void>()
    vi.stubGlobal('location', { ...window.location, origin: 'https://adm.solian.app', assign })

    await router.push('/admin')
    expect(assign).not.toHaveBeenCalled()
    expect(router.currentRoute.value.name).toBe('access-denied')
  })

  it('sends accounts without admin.view permission to access-denied', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<(input: RequestInfo | URL) => Promise<Response>>(async (input) => {
        const url = String(input)
        if (url.includes('/modules')) {
          return new Response(
            JSON.stringify({ modules: [{ id: 'app.solian.admin' }], capabilities: [] }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          )
        }
        if (url.includes('/accounts/me/permissions')) {
          return new Response(
            JSON.stringify({ permissions: [], is_superuser: false, can_access_admin: false }),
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

  it('allows non-superuser admins with admin.view permission', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<(input: RequestInfo | URL) => Promise<Response>>(async (input) => {
        const url = String(input)
        if (url.includes('/modules')) {
          return new Response(
            JSON.stringify({ modules: [{ id: 'app.solian.admin' }], capabilities: [] }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          )
        }
        if (url.includes('/accounts/me/permissions')) {
          return new Response(
            JSON.stringify({
              permissions: ['admin.view'],
              is_superuser: false,
              can_access_admin: true,
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          )
        }
        return new Response(
          JSON.stringify({ id: 'u2', name: 'mod', is_superuser: false }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }),
    )

    await router.push('/admin/wallet')
    expect(router.currentRoute.value.name).toBe('admin-wallet')
  })
})
