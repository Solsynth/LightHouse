import { createRouter, createWebHistory } from 'vue-router'
import type { RouteMeta } from 'vue-router'

import { MODULES } from '@/lib/modules'
import { i18n } from '@/lib/i18n'
import { StargateError } from '@/lib/api/client'
import { useModulesStore } from '@/stores/modules'
import { useNoticeStore } from '@/stores/notice'
import { useSessionStore } from '@/stores/session'

declare module 'vue-router' {
  interface RouteMeta {
    modules?: string[]
  }
}

export function stargateWebOrigin(): string {
  return (import.meta.env.VITE_STARGATE_WEB_URL || 'https://id.solian.app')
    .trim()
    .replace(/\/+$/, '')
}

/**
 * Builds the shared Solarpass sign-in URL (`id.solian.app/sign-in?redirectUri=...`).
 * Because `adm.solian.app` and `id.solian.app` share `.solian.app` cookies, signing
 * in there sets the session cookie for Portal and redirects right back.
 */
export function externalSignInUrl(returnPath = '/admin'): string {
  const origin = typeof window !== 'undefined' ? window.location.origin : 'https://adm.solian.app'
  const returnUrl = new URL(returnPath, origin).toString()
  return `${stargateWebOrigin()}/sign-in?redirectUri=${encodeURIComponent(returnUrl)}`
}

const adminMeta = (titleKey: string, modules: string[] = [MODULES.admin]) => ({
  titleKey,
  admin: true,
  full: true,
  fullBleed: true,
  modules,
})

const networkMeta = (titleKey: string) => ({
  titleKey,
  admin: true,
  full: true,
  fullBleed: true,
})

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: '/',
      redirect: '/admin',
    },
    {
      path: '/access-denied',
      name: 'access-denied',
      component: () => import('@/views/AccessDeniedView.vue'),
      meta: { public: true, narrow: true, titleKey: 'app.titles.admin' },
    },
    {
      path: '/admin',
      name: 'admin',
      component: () => import('@/views/admin/AdminOverview.vue'),
      meta: adminMeta('app.titles.admin'),
    },
    {
      path: '/admin/accounts',
      name: 'admin-accounts',
      component: () => import('@/views/admin/AdminAccounts.vue'),
      meta: adminMeta('app.titles.accounts'),
    },
    {
      path: '/admin/accounts/:name',
      name: 'admin-account',
      component: () => import('@/views/admin/AdminAccountDetail.vue'),
      meta: adminMeta('app.titles.account'),
    },
    {
      path: '/admin/permissions',
      name: 'admin-permissions',
      component: () => import('@/views/admin/AdminPermissions.vue'),
      meta: adminMeta('app.titles.permissions'),
    },
    {
      path: '/admin/permissions/:id',
      name: 'admin-permission-group',
      component: () => import('@/views/admin/AdminPermissionGroup.vue'),
      meta: adminMeta('app.titles.permissionGroup'),
    },
    {
      path: '/admin/cache',
      name: 'admin-cache',
      component: () => import('@/views/admin/AdminCache.vue'),
      meta: adminMeta('app.titles.cache'),
    },
    {
      path: '/admin/geography',
      name: 'admin-geography',
      component: () => import('@/views/admin/AdminGeography.vue'),
      meta: adminMeta('app.titles.geography'),
    },
    {
      path: '/admin/audit',
      name: 'admin-audit',
      component: () => import('@/views/admin/AdminAudit.vue'),
      meta: adminMeta('app.titles.audit'),
    },
    {
      path: '/admin/comms',
      name: 'admin-comms',
      component: () => import('@/views/admin/AdminComms.vue'),
      meta: adminMeta('app.titles.comms'),
    },
    {
      path: '/admin/realms',
      name: 'admin-realms',
      component: () => import('@/views/admin/AdminRealms.vue'),
      meta: adminMeta('app.titles.realms'),
    },
    {
      path: '/admin/realms/:slug',
      name: 'admin-realm',
      component: () => import('@/views/admin/AdminRealmDetail.vue'),
      meta: adminMeta('app.titles.realm'),
    },
    {
      path: '/admin/tickets',
      name: 'admin-tickets',
      component: () => import('@/views/admin/AdminTickets.vue'),
      meta: adminMeta('app.titles.tickets', [MODULES.admin, MODULES.tickets]),
    },
    {
      path: '/admin/tickets/:id',
      name: 'admin-ticket',
      component: () => import('@/views/admin/AdminTicketDetail.vue'),
      meta: adminMeta('app.titles.tickets', [MODULES.admin, MODULES.tickets]),
    },
    {
      path: '/admin/progression',
      name: 'admin-progression',
      component: () => import('@/views/admin/AdminProgression.vue'),
      meta: adminMeta('app.titles.progression'),
    },
    {
      path: '/admin/wallet',
      name: 'admin-wallet',
      component: () => import('@/views/admin/AdminWallet.vue'),
      meta: adminMeta('app.titles.wallet'),
    },
    {
      path: '/admin/domain-trust',
      name: 'admin-domain-trust',
      component: () => import('@/views/admin/AdminDomainTrust.vue'),
      meta: adminMeta('app.titles.domainTrust', [MODULES.admin, MODULES.domainTrust]),
    },
    {
      path: '/admin/modules',
      name: 'admin-modules',
      component: () => import('@/views/admin/AdminModules.vue'),
      meta: adminMeta('app.titles.modules'),
    },
    {
      path: '/network/services',
      name: 'network-services',
      component: () => import('@/views/network/ServicesView.vue'),
      meta: networkMeta('network.services.title'),
    },
    {
      path: '/network/blade',
      name: 'network-blade',
      component: () => import('@/views/network/BladeView.vue'),
      meta: networkMeta('network.blade.title'),
    },
    {
      path: '/network/drive',
      name: 'network-drive',
      component: () => import('@/views/network/DriveAdminView.vue'),
      meta: networkMeta('network.drive.title'),
    },
    {
      path: '/network/metoer',
      name: 'network-metoer',
      component: () => import('@/views/network/MetoerAdminView.vue'),
      meta: networkMeta('network.metoer.title'),
    },
    {
      path: '/network/sphere',
      name: 'network-sphere',
      component: () => import('@/views/network/SphereAdminView.vue'),
      meta: networkMeta('network.sphere.title'),
    },
    {
      path: '/network/pulsar',
      name: 'network-pulsar',
      component: () => import('@/views/network/PulsarAdminView.vue'),
      meta: networkMeta('network.pulsar.title'),
    },
    {
      path: '/:pathMatch(.*)*',
      name: 'not-found',
      component: () => import('@/views/NotFoundView.vue'),
      meta: { public: true, narrow: true, titleKey: 'app.titles.notFound' },
    },
  ],
  scrollBehavior: () => ({ top: 0 }),
})

const REDIRECT_GUARD_KEY = 'solarpass.portal.signin-redirect-at'

function recentlyRedirected(): boolean {
  try {
    const raw = sessionStorage.getItem(REDIRECT_GUARD_KEY)
    if (!raw) return false
    return Date.now() - Number(raw) < 10_000
  } catch {
    return false
  }
}

function markRedirected(): void {
  try {
    sessionStorage.setItem(REDIRECT_GUARD_KEY, String(Date.now()))
  } catch {}
}

router.beforeEach(async (to) => {
  const session = useSessionStore()
  let sessionFailed = false
  if (session.loading) {
    try {
      await session.load()
    } catch (error) {
      sessionFailed = true
      session.clear()
      const notice = useNoticeStore()
      notice.fail(
        error instanceof StargateError ? error.message : i18n.global.t('errors.requestFailed'),
      )
    }
  }

  const modules = useModulesStore()
  await modules.load()

  if (!to.meta.public && !session.signedIn) {
    if (sessionFailed || recentlyRedirected()) {
      return { name: 'access-denied' }
    }
    if (typeof window !== 'undefined') {
      markRedirected()
      window.location.assign(externalSignInUrl(to.fullPath))
    }
    return false
  }
  if (to.meta.admin && !session.canAccessAdmin) {
    return { name: 'access-denied' }
  }
  if (!modules.hasAll(to.meta.modules ?? [])) {
    if (session.signedIn && session.canAccessAdmin) {
      if (to.name !== 'admin' && modules.hasAll([MODULES.admin])) {
        return { name: 'admin' }
      }
      if (to.name !== 'network-services') {
        return { name: 'network-services' }
      }
    }
    return { name: 'access-denied' }
  }
  return true
})

export function applyRouteTitle(meta: RouteMeta) {
  const key = typeof meta.titleKey === 'string' ? meta.titleKey : 'app.titles.admin'
  document.title = `${i18n.global.t(key)} · Solarpass Portal`
}

router.afterEach((to) => {
  applyRouteTitle(to.meta)
})

export default router
