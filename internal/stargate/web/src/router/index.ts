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
    /**
     * Module IDs that must be enabled for this route to be served. A route
     * with an unmounted module is redirected by the global guard.
     */
    modules?: string[]
  }
}

/**
 * The token pair a social sign-in appends to its return URL, for clients that
 * cannot read the HttpOnly cookies the same redirect sets. This console reads
 * the cookie and never stores a token, so these parameters are erased from the
 * address the moment the app sees them.
 */
const SESSION_TOKEN_PARAMS = ['token', 'refreshToken', 'expiresIn', 'refreshExpiresIn'] as const

function withoutTokenParams(query: LocationQuery): LocationQuery {
  const rest: LocationQuery = { ...query }
  for (const key of SESSION_TOKEN_PARAMS) delete rest[key]
  return rest
}
const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: '/',
      redirect: '/account',
    },
    {
      path: '/sign-in',
      name: 'sign-in',
      component: () => import('@/views/SignInView.vue'),
      meta: { public: true, titleKey: 'app.titles.signIn' },
    },
    {
      path: '/create-account',
      name: 'create-account',
      component: () => import('@/views/CreateAccountView.vue'),
      meta: { public: true, titleKey: 'app.titles.createAccount' },
    },
    {
      path: '/auth/callback/:provider',
      name: 'auth-callback',
      component: () => import('@/views/CallbackView.vue'),
      meta: { public: true, titleKey: 'app.titles.continuingSignIn' },
    },
    {
      // The landing page Stargate redirects to when a social round-trip has no
      // explicit return URL: it picks the session up and drops the tokens.
      path: '/auth/success',
      name: 'auth-landing',
      component: () => import('@/views/AuthLandingView.vue'),
      meta: { public: true, titleKey: 'app.titles.continuingSignIn', narrow: true },
    },
    {
      path: '/auth/captcha',
      name: 'captcha',
      component: () => import('@/views/CaptchaView.vue'),
      meta: { public: true, titleKey: 'app.titles.verification' },
    },
    {
      // The consent screen is a two-column request — the app on one side, its
      // scopes and the decision on the other — so it takes the account card
      // rather than the single-column flow width.
      path: '/auth/authorize',
      name: 'authorize',
      component: () => import('@/views/AuthorizeView.vue'),
      meta: { titleKey: 'app.titles.authorizeApp' },
    },
    {
      // The device flow's verification URI: Stargate mints
      // `{siteUrl}/auth/device?code=XXXX-XXXX` and ships it in the device-code
      // response, so this is the path a person is told to open. Approving
      // needs a session; the user code is what identifies the request.
      path: '/auth/device',
      name: 'device',
      component: () => import('@/views/DeviceView.vue'),
      meta: { titleKey: 'app.titles.device' },
    },
    {
      path: '/auth/sudo',
      name: 'sudo',
      component: () => import('@/views/security/SudoView.vue'),
      meta: { titleKey: 'app.titles.sudo', narrow: true },
    },
    {
      path: '/recover',
      name: 'recover',
      component: () => import('@/views/RecoverView.vue'),
      meta: { public: true, titleKey: 'app.titles.resetPassword' },
    },
    {
      // Where the emailed magic-spell links land. Stargate mints
      // `{siteUrl}/spells/{word}` for verification and password-reset emails,
      // so this must stay a public route with the word in the path.
      path: '/spells/:word',
      name: 'spell',
      component: () => import('@/views/SpellView.vue'),
      meta: { public: true, titleKey: 'app.titles.spell', narrow: true },
    },
    {
      path: '/account',
      name: 'account',
      component: () => import('@/views/AccountView.vue'),
      meta: { titleKey: 'app.titles.profile', modules: [MODULES.profiles] },
    },
    {
      path: '/account/records',
      name: 'account-records',
      component: () => import('@/views/AccountRecordsView.vue'),
      meta: { titleKey: 'app.titles.records', wide: true },
    },
    {
      path: '/account/events',
      name: 'account-events',
      component: () => import('@/views/AccountEventsView.vue'),
      meta: { titleKey: 'app.titles.events', wide: true, modules: [MODULES.accountEvents] },
    },
    {
      path: '/account/tools',
      name: 'account-tools',
      component: () => import('@/views/AccountToolsView.vue'),
      meta: { titleKey: 'app.titles.tools', wide: true },
    },
    {
      path: '/wallet',
      name: 'wallet',
      component: () => import('@/views/wallet/WalletOverviewView.vue'),
      meta: { titleKey: 'app.titles.wallet', wide: true, modules: [MODULES.wallet] },
    },
    {
      path: '/wallet/subscriptions',
      name: 'wallet-subscriptions',
      component: () => import('@/views/wallet/WalletSubscriptionsView.vue'),
      meta: { titleKey: 'app.titles.subscriptions', wide: true, modules: [MODULES.wallet] },
    },
    {
      path: '/wallet/gifts',
      name: 'wallet-gifts',
      component: () => import('@/views/wallet/WalletGiftsView.vue'),
      meta: { titleKey: 'app.titles.gifts', wide: true, modules: [MODULES.wallet] },
    },
    {
      path: '/wallet/orders',
      name: 'wallet-orders',
      component: () => import('@/views/wallet/WalletOrdersView.vue'),
      meta: { titleKey: 'app.titles.orders', wide: true, modules: [MODULES.wallet] },
    },
    {
      path: '/wallet/funds',
      name: 'wallet-funds',
      component: () => import('@/views/wallet/WalletFundsView.vue'),
      meta: { titleKey: 'app.titles.funds', wide: true, modules: [MODULES.wallet] },
    },
    {
      path: '/realms',
      name: 'realms',
      component: () => import('@/views/RealmsView.vue'),
      meta: { titleKey: 'app.titles.realms', wide: true, modules: [MODULES.realm] },
    },
    {
      // The social graph. The path matches the action URI Stargate attaches to
      // friend-request pushes and the deep link the fleet's app links declare,
      // so a notification opens this page rather than the not-found route.
      path: '/account/relationships',
      name: 'relationships',
      component: () => import('@/views/RelationshipsView.vue'),
      meta: { titleKey: 'app.titles.relationships', wide: true, modules: [MODULES.relationships] },
    },
    {
      path: '/security',
      redirect: '/security/sessions',
    },
    {
      path: '/security/sessions',
      name: 'sessions',
      component: () => import('@/views/security/SessionsView.vue'),
      meta: { titleKey: 'app.titles.sessions', wide: true, modules: [MODULES.accounts] },
    },
    {
      // Devices are the auth clients a session binds to: one row per browser
      // or app install, with the sessions it authorized. Revoking a device
      // expires every session on it, which is why it sits beside Sessions.
      path: '/security/devices',
      name: 'devices',
      component: () => import('@/views/security/DevicesView.vue'),
      meta: { titleKey: 'app.titles.devices', wide: true, modules: [MODULES.accounts] },
    },
    {
      path: '/security/factors',
      name: 'factors',
      component: () => import('@/views/security/FactorsView.vue'),
      meta: { titleKey: 'app.titles.signInFactors', modules: [MODULES.accounts] },
    },
    {
      path: '/security/passkeys',
      name: 'passkeys',
      component: () => import('@/views/security/PasskeysView.vue'),
      meta: { titleKey: 'app.titles.passkeys', modules: [MODULES.accounts] },
    },
    {
      path: '/security/keys',
      name: 'keys',
      component: () => import('@/views/security/KeysView.vue'),
      meta: { titleKey: 'app.titles.keys', modules: [MODULES.keys] },
    },
    {
      path: '/security/contacts',
      name: 'contacts',
      component: () => import('@/views/security/ContactsView.vue'),
      meta: { titleKey: 'app.titles.contacts', modules: [MODULES.accounts] },
    },
    {
      path: '/security/connections',
      name: 'connections',
      component: () => import('@/views/security/ConnectionsView.vue'),
      meta: { titleKey: 'app.titles.connections', modules: [MODULES.accounts] },
    },
    {
      path: '/security/preferences',
      name: 'preferences',
      component: () => import('@/views/security/PreferencesView.vue'),
      meta: { titleKey: 'app.titles.securityMode', modules: [MODULES.accounts] },
    },
    {
      path: '/security/e2ee',
      name: 'e2ee',
      component: () => import('@/views/security/E2eeView.vue'),
      meta: { titleKey: 'app.titles.e2ee', modules: [MODULES.e2ee] },
    },
    {
      path: '/activity',
      name: 'activity',
      component: () => import('@/views/ActivityView.vue'),
      meta: { titleKey: 'app.titles.activity', wide: true, modules: [MODULES.accounts] },
    },
    {
      // The support desk: a request index beside the correspondence it opens.
      // Both panes live under one layout so a queue change does not remount
      // the thread, and a deep link still resolves to one ticket.
      path: '/support',
      component: () => import('@/views/support/SupportLayout.vue'),
      meta: { titleKey: 'app.titles.support', wide: true, modules: [MODULES.tickets] },
      children: [
        {
          path: '',
          name: 'support',
          component: () => import('@/views/support/SupportHome.vue'),
        },
        {
          path: 'new',
          name: 'support-new',
          component: () => import('@/views/support/NewTicketView.vue'),
        },
        {
          path: ':id',
          name: 'support-ticket',
          component: () => import('@/views/support/SupportTicketView.vue'),
        },
      ],
    },
    {
      path: '/admin',
      name: 'admin',
      component: () => import('@/views/admin/AdminOverview.vue'),
      meta: {
        titleKey: 'app.titles.admin',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/accounts',
      name: 'admin-accounts',
      component: () => import('@/views/admin/AdminAccounts.vue'),
      meta: {
        titleKey: 'app.titles.accounts',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/accounts/:name',
      name: 'admin-account',
      component: () => import('@/views/admin/AdminAccountDetail.vue'),
      meta: {
        titleKey: 'app.titles.account',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/permissions',
      name: 'admin-permissions',
      component: () => import('@/views/admin/AdminPermissions.vue'),
      meta: {
        titleKey: 'app.titles.permissions',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/permissions/:id',
      name: 'admin-permission-group',
      component: () => import('@/views/admin/AdminPermissionGroup.vue'),
      meta: {
        titleKey: 'app.titles.permissionGroup',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/cache',
      name: 'admin-cache',
      component: () => import('@/views/admin/AdminCache.vue'),
      meta: {
        titleKey: 'app.titles.cache',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/geography',
      name: 'admin-geography',
      component: () => import('@/views/admin/AdminGeography.vue'),
      meta: {
        titleKey: 'app.titles.geography',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/audit',
      name: 'admin-audit',
      component: () => import('@/views/admin/AdminAudit.vue'),
      meta: {
        titleKey: 'app.titles.audit',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/comms',
      name: 'admin-comms',
      component: () => import('@/views/admin/AdminComms.vue'),
      meta: {
        titleKey: 'app.titles.comms',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/realms',
      name: 'admin-realms',
      component: () => import('@/views/admin/AdminRealms.vue'),
      meta: {
        titleKey: 'app.titles.realms',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/realms/:slug',
      name: 'admin-realm',
      component: () => import('@/views/admin/AdminRealmDetail.vue'),
      meta: {
        titleKey: 'app.titles.realm',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/tickets',
      name: 'admin-tickets',
      component: () => import('@/views/admin/AdminTickets.vue'),
      meta: {
        titleKey: 'app.titles.tickets',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin, MODULES.tickets],
      },
    },
    {
      path: '/admin/tickets/:id',
      name: 'admin-ticket',
      component: () => import('@/views/admin/AdminTicketDetail.vue'),
      meta: {
        titleKey: 'app.titles.tickets',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin, MODULES.tickets],
      },
    },
    {
      path: '/admin/progression',
      name: 'admin-progression',
      component: () => import('@/views/admin/AdminProgression.vue'),
      meta: {
        titleKey: 'app.titles.progression',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/wallet',
      name: 'admin-wallet',
      component: () => import('@/views/admin/AdminWallet.vue'),
      meta: {
        titleKey: 'app.titles.wallet',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/admin/domain-trust',
      name: 'admin-domain-trust',
      component: () => import('@/views/admin/AdminDomainTrust.vue'),
      meta: {
        titleKey: 'app.titles.domainTrust',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin, MODULES.domainTrust],
      },
    },
    {
      path: '/admin/modules',
      name: 'admin-modules',
      component: () => import('@/views/admin/AdminModules.vue'),
      meta: {
        titleKey: 'app.titles.modules',
        admin: true,
        full: true,
        fullBleed: true,
        modules: [MODULES.admin],
      },
    },
    {
      path: '/@:name',
      name: 'public-profile',
      component: () => import('@/views/PublicProfileView.vue'),
      meta: { public: true, profile: true, edgeToEdge: true, titleKey: 'app.titles.profile' },
    },
    {
      path: '/:pathMatch(.*)*',
      name: 'not-found',
      component: () => import('@/views/NotFoundView.vue'),
      meta: { public: true, titleKey: 'app.titles.notFound' },
    },
  ],
  scrollBehavior: () => ({ top: 0 }),
})

router.beforeEach(async (to) => {
  const session = useSessionStore()
  // A social sign-in appends its token pair to the return URL for clients that
  // cannot read cookies. This console never stores tokens, so they are dropped
  // before anything else sees the address — they must not reach history, a
  // shared link, or a log.
  if (SESSION_TOKEN_PARAMS.some((key) => to.query[key] !== undefined)) {
    return { path: to.path, query: withoutTokenParams(to.query), hash: to.hash, replace: true }
  }
  if (session.loading) {
    try {
      await session.load()
    } catch (error) {
      // A boot read that fails for any reason other than the normal signed-out
      // answer must not abort the first navigation: Vue Router would leave the
      // shell mounted with no view behind it, forever. Drop the half-resolved
      // session so the gate below sends the person to a page they can act
      // from, and say what failed.
      session.clear()
      const notice = useNoticeStore()
      notice.fail(
        error instanceof StargateError ? error.message : i18n.global.t('errors.requestFailed'),
      )
    }
  }

  // The module set is a single cached read, shared by every navigation. It
  // must land before the module gate below can decide anything; a failed
  // read leaves the gates open, so the console keeps working.
  const modules = useModulesStore()
  await modules.load()

  if (!to.meta.public && !session.signedIn) {
    return { name: 'sign-in', query: { next: to.fullPath } }
  }
  // A shared sign-in may be opened by an already-signed-in person (another app
  // links to it, or a previous round-trip left the cookie). The page resolves
  // where the hand-off goes and leaves immediately; bouncing to the account
  // page here would strand the app that sent them.
  if (
    to.meta.public &&
    session.signedIn &&
    (to.name === 'sign-in' || to.name === 'create-account') &&
    !(to.name === 'sign-in' && requestedLanding(to.query) !== '')
  ) {
    return { name: 'account' }
  }
  if (to.meta.admin && session.account?.is_superuser !== true) {
    return { name: 'account' }
  }

  // A route whose serving module is not mounted is unreachable: send the
  // navigation to a surface that is always served. The fallback is the same
  // one this route would get while signed out, so the outcome never depends
  // on the session state.
  if (!modules.hasAll(to.meta.modules ?? [])) {
    // Signed-in visitors keep their account page when it is served; a chain
    // of disabled modules (profiles + accounts) falls back to sign-in, which
    // the required auth module alone mounts.
    if (session.signedIn && modules.hasAll([MODULES.profiles])) return { name: 'account' }
    return { name: 'sign-in' }
  }
  return true
})

/** Sets the document title from the route's translation key. */
export function applyRouteTitle(meta: RouteMeta) {
  const key = typeof meta.titleKey === 'string' ? meta.titleKey : 'app.console'
  document.title = `${i18n.global.t(key)} · Solarpass`
}

router.afterEach((to) => {
  applyRouteTitle(to.meta)
})

export default router
