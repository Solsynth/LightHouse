<script setup lang="ts">
import { computed, watch } from 'vue'
import type { Component } from 'vue'
import {
  Activity16,
  Friendship16,
  Group16,
  HelpDesk16,
  SettingsAdjust16,
  User16,
  Wallet16,
} from '@carbon/icons-vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import {
  AccountMenu,
  AppBar,
  AppBarNav,
  BrandLockup,
  LocaleSwitch,
  PageFooter,
  StatusNotice,
  ThemeToggle,
} from '@solsynth/island-ui'
import type { AccountIdentity, AccountMenuItem, AppBarNavItem } from '@solsynth/island-ui'

import { MODULES } from '@/lib/modules'
import { buildUrl } from '@/lib/api/client'
import { applyRouteTitle } from '@/router'
import type { Locale } from '@/lib/prefs'
import { useModulesStore } from '@/stores/modules'
import { useNoticeStore } from '@/stores/notice'
import { useSessionStore } from '@/stores/session'
import { useUiStore } from '@/stores/ui'
import ElevationSheet from '@/components/ElevationSheet.vue'
import PendingLoginPrompt from '@/components/PendingLoginPrompt.vue'
import ConfuseSpinner from '@/components/ConfuseSpinner.vue'

const session = useSessionStore()
const notice = useNoticeStore()
const ui = useUiStore()
const modules = useModulesStore()
const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()

interface NavItem {
  to: string
  labelKey: string
  icon: Component
  scope: 'account' | 'security'
  match: string
  /** Module IDs that must be mounted for this entry's routes to exist. */
  modules?: string[]
}

const nav: NavItem[] = [
  {
    to: '/account',
    labelKey: 'app.nav.profile',
    icon: User16,
    scope: 'account',
    match: '/account',
    modules: [MODULES.profiles],
  },
  {
    to: '/account/relationships',
    labelKey: 'app.nav.friends',
    icon: Friendship16,
    scope: 'account',
    match: '/account/relationships',
    modules: [MODULES.relationships],
  },
  {
    to: '/wallet',
    labelKey: 'app.nav.wallet',
    icon: Wallet16,
    scope: 'account',
    match: '/wallet',
    modules: [MODULES.wallet],
  },
  {
    to: '/realms',
    labelKey: 'app.nav.realms',
    icon: Group16,
    scope: 'account',
    match: '/realms',
    modules: [MODULES.realm],
  },
  {
    to: '/security/sessions',
    labelKey: 'app.nav.settings',
    icon: SettingsAdjust16,
    scope: 'security',
    match: '/security',
    modules: [MODULES.accounts],
  },
  {
    to: '/activity',
    labelKey: 'app.nav.activity',
    icon: Activity16,
    scope: 'account',
    match: '/activity',
    modules: [MODULES.accounts],
  },
  {
    to: '/support',
    labelKey: 'app.nav.support',
    icon: HelpDesk16,
    scope: 'account',
    match: '/support',
    modules: [MODULES.tickets],
  },
]

const activeSection = computed(() => {
  const path = route.path
  if (path.startsWith('/account/relationships')) return '/account/relationships'
  if (path.startsWith('/wallet')) return '/wallet'
  if (path.startsWith('/realms')) return '/realms'
  if (path.startsWith('/support')) return '/support'
  if (path.startsWith('/activity')) return '/activity'
  if (path.startsWith('/security')) return '/security'
  return '/account'
})

// A nav entry disappears when the module serving its routes is not mounted:
// the router redirects those routes anyway, and a tab that always lands on the
// fallback is worse than no tab.
const navItems = computed<AppBarNavItem[]>(() =>
  nav
    .filter((item) => modules.hasAll(item.modules ?? []))
    .map((item) => ({
      key: item.to,
      label: t(item.labelKey),
      icon: item.icon,
      to: item.to,
      active: activeSection.value === item.match,
    })),
)

// Route width tiers. Public flows stay narrow, account pages take a reading
// column, and data surfaces (ledgers, admin pages) get the wider column.
const containerWidth = computed(() => {
  if (route.meta.narrow) return 'max-w-[460px]'
  if (route.meta.full) return 'max-w-none'
  if (route.meta.wide) return 'max-w-[1120px]'
  if (route.meta.profile) return 'max-w-[880px]'
  if (route.meta.public || !session.signedIn) return 'max-w-[460px]'
  return 'max-w-[880px]'
})

// Public flow pages are single-purpose, and a sign-in that just succeeded
// must not flash the console's navigation on its way out.
const showNav = computed(
  () =>
    session.signedIn &&
    !route.meta.public &&
    !route.path.startsWith('/auth/') &&
    route.name !== 'public-profile',
)

// Vue Router renders nothing until its first navigation resolves, and that
// navigation waits for the session and module reads. Without a placeholder the
// page stays blank for that whole window.
const booting = computed(() => route.matched.length === 0)

const publicPath = computed(() => `/@${encodeURIComponent(session.account?.name ?? '')}`)

const accountIdentity = computed<AccountIdentity | null>(() => {
  if (!session.signedIn || !session.account) return null
  const account = session.account
  const picture = account.profile?.picture
  const avatar = picture
    ? picture.url || buildUrl(`/accounts/${encodeURIComponent(account.name)}/picture`)
    : undefined
  return {
    name: account.nick || account.name || session.identity?.name || 'Account',
    handle: account.name || session.identity?.name || '',
    avatar,
  }
})

const accountItems = computed<AccountMenuItem[]>(() => [
  { key: 'profile', label: t('app.publicProfile'), to: publicPath.value },
])

const locales = computed(() => [
  { value: 'en', label: t('app.languageEnglish') },
  { value: 'zh-CN', label: t('app.languageChinese') },
])

const embedChrome = computed(
  () =>
    route.name === 'captcha' &&
    (route.query.embed === '1' || (typeof window !== 'undefined' && window.parent !== window)),
)

const barClaimed = computed(() => (route.meta.public ? 'scroll' : 'always'))

async function signOut() {
  await session.signOut()
  notice.ok(t('app.sessionEnded'))
  await router.push('/sign-in')
}

function setLocale(next: string) {
  ui.setLocale(next as Locale)
}

// Route changes set the title; a language switch must rewrite it for the
// page that is already open.
watch(locale, () => applyRouteTitle(route.meta))

const year = new Date().getFullYear()
</script>

<template>
  <div class="flex min-h-dvh flex-col bg-base-100 text-base-content">
    <a
      href="#main"
      class="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-4 focus:z-50 focus:rounded-chip focus:bg-base-300 focus:px-3 focus:py-2 focus:text-xs"
    >
      {{ t('app.skipToContent') }}
    </a>

    <AppBar v-if="!embedChrome" :sticky="true" :claimed="barClaimed">
      <template #start>
        <RouterLink to="/" :aria-label="t('app.home')" class="shrink-0">
          <BrandLockup name="SOLARPASS" :tagline="t('app.network')" src="/icon-outline.svg" />
        </RouterLink>
      </template>

      <AppBarNav v-if="showNav" :items="navItems" />

      <template #actions>
        <span
          v-if="session.signedIn && session.elevated"
          class="hidden items-center gap-1.5 text-2xs text-primary sm:flex"
          :title="t('app.elevatedHint')"
        >
          <span class="dot bg-primary" />
          {{ t('app.elevated') }}
        </span>
        <RouterLink
          v-if="session.signedIn && route.meta.public"
          to="/account"
          class="btn btn-primary btn-xs"
        >
          {{ t('app.console') }}
        </RouterLink>
        <AccountMenu
          v-if="session.signedIn"
          :account="accountIdentity"
          :items="accountItems"
          :sign-out-label="t('app.signOut')"
          @signout="signOut"
        />
        <RouterLink
          v-else-if="route.name !== 'sign-in'"
          to="/sign-in"
          class="btn btn-primary btn-xs"
        >
          {{ t('app.titles.signIn') }}
        </RouterLink>
      </template>
    </AppBar>

    <main
      id="main"
      class="mx-auto flex w-full flex-1 flex-col px-page py-7 sm:px-page-wide sm:py-9"
      :class="[containerWidth, route.meta.narrow ? 'justify-center' : '']"
    >
      <div
        v-if="booting"
        class="flex min-h-[260px] flex-col items-center justify-center py-14 text-center"
        role="status"
        aria-live="polite"
      >
        <ConfuseSpinner text="0.o o.0" size="3.5rem" font-size="1.5rem" class="text-primary" />
        <p class="mt-3 text-2xs tracking-[0.06em] text-faint">{{ t('common.loading') }}</p>
      </div>

      <RouterView v-else v-slot="{ Component, route: currentRoute }">
        <Transition name="step" mode="out-in">
          <component :is="Component" :key="currentRoute.path" />
        </Transition>
      </RouterView>
    </main>

    <div
      v-if="!embedChrome"
      class="mx-auto w-full px-page pb-6 sm:px-page-wide"
      :class="containerWidth"
    >
      <PageFooter :copyright="t('app.copyright', { year })">
        <template #links>
          <ThemeToggle :model-value="ui.theme" @update:model-value="ui.setTheme($event)" />
          <LocaleSwitch
            :model-value="ui.locale"
            :locales="locales"
            :label="t('app.language')"
            @update:model-value="setLocale"
          />
        </template>
      </PageFooter>
    </div>

    <StatusNotice
      :items="notice.items"
      :dismiss-label="t('common.dismiss')"
      @dismiss="notice.dismiss"
    />
    <ElevationSheet />
    <PendingLoginPrompt />
  </div>
</template>
