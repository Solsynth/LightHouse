<script setup lang="ts">
import { computed, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'
import {
  Activity16,
  ApplicationWeb16,
  Certificate16,
  ChartLine16,
  CloudUpload16,
  Dashboard16,
  DataBase16,
  Earth16,
  Group16,
  HelpDesk16,
  Notification16,
  Screen16,
  Security16,
  Terminal16,
  Time16,
  Tools16,
  UserMultiple16,
  Wallet16,
} from '@carbon/icons-vue'

import { MODULES } from '@/lib/modules'
import { useModulesStore } from '@/stores/modules'

/**
 * The admin surface's map. A rail instead of a tab strip because the console
 * has more destinations than fit in one line: grouping by the job an operator
 * is doing keeps the current section visible even on a narrow window, and the
 * strip falls back to a horizontal scroller below `lg`.
 */
type RailItem = {
  label: string
  to: string
  icon: Component
}

const { t } = useI18n()
const route = useRoute()
const modules = useModulesStore()

const groups = computed<{ key: string; label: string; items: RailItem[] }[]>(() => {
  const operations: RailItem[] = [
    { label: t('adminNav.overview'), to: '/admin', icon: Dashboard16 },
    { label: t('adminNav.audit'), to: '/admin/audit', icon: Time16 },
  ]
  const identity: RailItem[] = [
    { label: t('adminNav.accounts'), to: '/admin/accounts', icon: UserMultiple16 },
    { label: t('adminNav.permissions'), to: '/admin/permissions', icon: Security16 },
  ]
  const support: RailItem[] = [
    ...(modules.hasAll([MODULES.tickets])
      ? [{ label: t('adminNav.tickets'), to: '/admin/tickets', icon: HelpDesk16 }]
      : []),
    { label: t('adminNav.comms'), to: '/admin/comms', icon: Notification16 },
  ]
  const community: RailItem[] = [
    { label: t('adminNav.realms'), to: '/admin/realms', icon: Group16 },
    { label: t('adminNav.progression'), to: '/admin/progression', icon: ChartLine16 },
    { label: t('adminNav.wallet'), to: '/admin/wallet', icon: Wallet16 },
  ]
  const platform: RailItem[] = [
    ...(modules.hasAll([MODULES.domainTrust])
      ? [{ label: t('adminNav.domainTrust'), to: '/admin/domain-trust', icon: Certificate16 }]
      : []),
    { label: t('adminNav.modules'), to: '/admin/modules', icon: Tools16 },
    { label: t('adminNav.cache'), to: '/admin/cache', icon: DataBase16 },
    { label: t('adminNav.geography'), to: '/admin/geography', icon: Earth16 },
  ]
  const network: RailItem[] = [
    { label: t('adminNav.blade'), to: '/network/blade', icon: ApplicationWeb16 },
    { label: t('adminNav.drive'), to: '/network/drive', icon: CloudUpload16 },
    { label: t('adminNav.metoer'), to: '/network/metoer', icon: Terminal16 },
    { label: t('adminNav.sphere'), to: '/network/sphere', icon: Screen16 },
    { label: t('adminNav.pulsar'), to: '/network/pulsar', icon: Activity16 },
  ]
  return [
    { key: 'operations', label: t('adminRail.groups.operations'), items: operations },
    { key: 'identity', label: t('adminRail.groups.identity'), items: identity },
    { key: 'support', label: t('adminRail.groups.support'), items: support },
    { key: 'community', label: t('adminRail.groups.community'), items: community },
    { key: 'platform', label: t('adminRail.groups.platform'), items: platform },
    { key: 'network', label: t('adminRail.groups.network'), items: network },
  ]
})

function isActive(to: string): boolean {
  if (to === '/admin') return route.path === '/admin'
  return route.path === to || route.path.startsWith(`${to}/`)
}

const itemClass = (to: string) =>
  isActive(to)
    ? 'bg-base-300/75 text-base-content'
    : 'text-faint hover:bg-base-200/70 hover:text-dim'
</script>

<template>
  <aside class="hidden w-[218px] shrink-0 lg:block" :aria-label="t('adminNav.aria')">
    <nav class="sticky top-[5.5rem] max-h-[calc(100dvh-7rem)] overflow-y-auto pb-6 scrollbar-none">
      <div v-for="group in groups" :key="group.key" class="mb-5 last:mb-0">
        <p class="px-2.5 text-2xs uppercase tracking-[0.14em] text-faint">{{ group.label }}</p>
        <ul class="mt-1.5 space-y-0.5">
          <li v-for="item in group.items" :key="item.to">
            <RouterLink
              :to="item.to"
              class="flex items-center gap-2.5 rounded-control px-2.5 py-1.5 text-xs transition-colors"
              :class="itemClass(item.to)"
              :aria-current="isActive(item.to) ? 'page' : undefined"
            >
              <component :is="item.icon" class="size-4 shrink-0 opacity-80" aria-hidden="true" />
              <span class="truncate">{{ item.label }}</span>
            </RouterLink>
          </li>
        </ul>
      </div>
    </nav>
  </aside>

  <nav
    class="mb-5 flex gap-1 overflow-x-auto pb-1 scrollbar-none lg:hidden"
    :aria-label="t('adminNav.aria')"
  >
    <RouterLink
      v-for="item in groups.flatMap((group) => group.items)"
      :key="item.to"
      :to="item.to"
      class="flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-control px-2.5 py-1.5 text-2xs transition-colors"
      :class="itemClass(item.to)"
      :aria-current="isActive(item.to) ? 'page' : undefined"
    >
      <component :is="item.icon" class="size-3.5 shrink-0 opacity-80" aria-hidden="true" />
      {{ item.label }}
    </RouterLink>
  </nav>
</template>
