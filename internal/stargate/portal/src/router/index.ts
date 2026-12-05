import { createRouter, createWebHistory } from 'vue-router'
import type { LocationQuery, RouteMeta } from 'vue-router'

import { MODULES } from '@/lib/modules'
import { requestedLanding } from '@/lib/signInTarget'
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

const SESSION_TOKEN_PARAMS = ['token', 'refreshToken', 'expiresIn', 'refreshExpiresIn'] as const

function withoutTokenParams(query: LocationQuery): LocationQuery {
  const rest: LocationQuery = { ...query }
  for (const key of SESSION_TOKEN_PARAMS) delete rest[key]
  return rest
}

const adminMeta = (titleKey: string, modules: string[] = [MODULES.admin]) => ({
  titleKey,
  admin: true,
  full: true,
  fullBleed: true,
  modules,
})

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: '/',
      redirect: '/admin',
    },
    {
      path: '/sign-in',
      name: 'sign-in',
      component: () => import('@/views/SignInView.vue'),
      meta: { public: true, narrow: true, titleKey: 'app.titles.signIn' },
    },
    {
      path: '/auth/callback/:provider',
      name: 'auth-callback',
      component: () => import('@/views/CallbackView.vue'),
      meta: { public: true, narrow: true, titleKey: 'app.titles.continuingSignIn' },
    },
    {
      path: '/auth/success',
      name: 'auth-landing',
      component: () => import('@/views/AuthLandingView.vue'),
      meta: { public: true, narrow: true, titleKey: 'app.titles.continuingSignIn' },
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
      meta: adminMeta('network.services.title'),
    },
    {
      path: '/network/blade',
      name: 'network-blade',
      component: () => import('@/views/network/BladeView.vue'),
      meta: adminMeta('network.blade.title'),
    },
    {
      path: '/network/drive',
      name: 'network-drive',
      component: () => import('@/views/network/DriveAdminView.vue'),
      meta: adminMeta('network.drive.title'),
    },
    {
      path: '/network/metoer',
      name: 'network-metoer',
      component: () => import('@/views/network/MetoerAdminView.vue'),
      meta: adminMeta('network.metoer.title'),
    },
    {
      path: '/network/sphere',
      name: 'network-sphere',
      component: () => import('@/views/network/SphereAdminView.vue'),
      meta: adminMeta('network.sphere.title'),
    },
    {
      path: '/network/pulsar',
      name: 'network-pulsar',
      component: () => import('@/views/network/PulsarAdminView.vue'),
      meta: adminMeta('network.pulsar.title'),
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

router.beforeEach(async (to) => {
  const session = useSessionStore()
  if (SESSION_TOKEN_PARAMS.some((key) => to.query[key] !== undefined)) {
    return { path: to.path, query: withoutTokenParams(to.query), hash: to.hash, replace: true }
  }
  if (session.loading) {
    try {
      await session.load()
    } catch (error) {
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
    return { name: 'sign-in', query: { next: to.fullPath } }
  }
  if (
    to.name === 'sign-in' &&
    session.signedIn &&
    requestedLanding(to.query) === ''
  ) {
    return session.account?.is_superuser === true
      ? { name: 'admin' }
      : { name: 'access-denied' }
  }
  if (to.meta.admin && session.account?.is_superuser !== true) {
    return { name: 'access-denied' }
  }
  if (!modules.hasAll(to.meta.modules ?? [])) {
    if (session.signedIn && session.account?.is_superuser === true && to.name !== 'admin') {
      return { name: 'admin' }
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
