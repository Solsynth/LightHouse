<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Renew16 } from '@carbon/icons-vue'
import { RouterLink } from 'vue-router'

import { adminApi, ticketApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { AdminDashboard, CacheStats } from '@/lib/api/types'
import { bytes, compactNumber, utcStamp } from '@/lib/format'
import { MODULES } from '@/lib/modules'
import { useModulesStore } from '@/stores/modules'
import PageHeader from '@/components/PageHeader.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import IconButton from '@/components/IconButton.vue'
import ActivityBars from '@/components/charts/ActivityBars.vue'
import StatTile from '@/components/charts/StatTile.vue'

const { t } = useI18n()
const modules = useModulesStore()

const days = ref(30)
const dashboard = ref<AdminDashboard | null>(null)
const cache = ref<CacheStats | null>(null)
const openTickets = ref<number | null>(null)
const progressTickets = ref<number | null>(null)
const loading = ref(true)
const error = ref('')

const ticketsEnabled = computed(() => modules.hasAll([MODULES.tickets]))
const totals = computed(() => dashboard.value?.totals)

const labels = computed(() => dashboard.value?.series.map((point) => point.day) ?? [])
const pulseGroups = computed(() => [
  {
    key: 'accounts',
    label: t('admin.overview.seriesAccounts'),
    values: dashboard.value?.series.map((point) => point.accounts_created) ?? [],
    tone: 'primary' as const,
  },
  {
    key: 'sessions',
    label: t('admin.overview.seriesSessions'),
    values: dashboard.value?.series.map((point) => point.sessions_created) ?? [],
    tone: 'info' as const,
  },
  {
    key: 'actions',
    label: t('admin.overview.seriesActions'),
    values: dashboard.value?.series.map((point) => point.actions_recorded) ?? [],
    tone: 'success' as const,
  },
])

const cacheRatio = computed(() =>
  cache.value ? `${(cache.value.hit_ratio * 100).toFixed(1)}%` : '',
)

const topCountries = computed(() => {
  const buckets = dashboard.value?.geography.buckets ?? []
  const merged = new Map<string, { label: string; count: number }>()
  for (const bucket of buckets) {
    const key = bucket.country_code
    const label = bucket.country || bucket.country_code
    const current = merged.get(key)
    if (current) current.count += bucket.user_count
    else merged.set(key, { label, count: bucket.user_count })
  }
  return [...merged.values()].sort((a, b) => b.count - a.count).slice(0, 7)
})

const geographyTotal = computed(() => dashboard.value?.geography.accounts_with_location ?? 0)
const largestCountry = computed(() => Math.max(1, topCountries.value[0]?.count ?? 1))

const rangeNote = computed(() => t('admin.overview.rangeNote', { days: days.value }))

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [dashboardResult, cacheResult, openResult, progressResult] = await Promise.all([
      adminApi.dashboard(days.value),
      adminApi.cacheStats().catch(() => null),
      ticketsEnabled.value
        ? ticketApi
            .count({ status: 0 })
            .then((result) => result.count)
            .catch(() => null)
        : Promise.resolve(null),
      ticketsEnabled.value
        ? ticketApi
            .count({ status: 1 })
            .then((result) => result.count)
            .catch(() => null)
        : Promise.resolve(null),
    ])
    dashboard.value = dashboardResult
    cache.value = cacheResult
    openTickets.value = openResult
    progressTickets.value = progressResult
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('admin.overview.errorLoad')
  } finally {
    loading.value = false
  }
}

function setRange(value: number) {
  if (days.value === value) return
  days.value = value
  void load()
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader :title="t('admin.overview.title')" :description="t('admin.overview.description')">
      <template #actions>
        <div class="flex items-center gap-0.5 rounded-control bg-base-200/60 p-0.5">
          <button
            v-for="value in [7, 30, 90]"
            :key="value"
            type="button"
            class="rounded-control px-2.5 py-1 text-2xs transition-colors"
            :class="
              days === value
                ? 'bg-base-300 text-base-content'
                : 'text-faint hover:text-dim'
            "
            :aria-pressed="days === value"
            @click="setRange(value)"
          >
            {{ t('admin.overview.rangeDays', { n: value }) }}
          </button>
        </div>
        <IconButton :label="t('common.refresh')" :disabled="loading" @click="load">
          <Renew16 aria-hidden="true" />
        </IconButton>
      </template>
    </PageHeader>

    <p v-if="error" class="note note-error mb-5">{{ error }}</p>

    <div class="grid gap-2.5 sm:grid-cols-2 xl:grid-cols-4">
      <StatTile
        :label="t('admin.overview.statAccounts')"
        :value="compactNumber(totals?.total_accounts)"
        :note="
          t('admin.overview.statAccountsNote', {
            active: compactNumber(totals?.activated_accounts),
            n: compactNumber(totals?.new_accounts_in_range),
          })
        "
        :spark="dashboard?.series.map((point) => point.accounts_created)"
      />
      <StatTile
        :label="t('admin.overview.statSessions')"
        :value="compactNumber(totals?.new_sessions_in_range)"
        :note="
          t('admin.overview.statSessionsNote', {
            n: compactNumber(totals?.active_sessions),
            devices: compactNumber(totals?.active_devices),
          })
        "
        :spark="dashboard?.series.map((point) => point.sessions_created)"
        tone="info"
      />
      <StatTile
        :label="t('admin.overview.statActiveToday')"
        :value="compactNumber(totals?.active_users_last_day)"
        :note="
          t('admin.overview.statActiveNote', {
            week: compactNumber(totals?.active_users_last_week),
            month: compactNumber(totals?.active_users_last_month),
          })
        "
        tone="success"
      />
      <StatTile
        :label="t('admin.overview.statRestricted')"
        :value="compactNumber(totals?.restricted_accounts)"
        :note="
          t('admin.overview.statRestrictedNote', {
            n: compactNumber(totals?.new_punishments_in_range),
          })
        "
        tone="warning"
      />
    </div>

    <div class="mt-6 grid gap-6 xl:grid-cols-[minmax(0,1fr)_350px]">
      <ConsolePanel :title="t('admin.overview.pulseTitle')" :note="rangeNote">
        <LoadingSkeleton v-if="loading && !dashboard" :rows="3" :columns="[5]" :rules="false" />
        <ActivityBars
          v-else-if="labels.length"
          :labels="labels"
          :groups="pulseGroups"
          :format-value="compactNumber"
        />
        <p v-else class="voice py-6 text-[12px]">{{ t('admin.overview.pulseEmpty') }}</p>

        <template #footer>
          <div class="flex flex-wrap items-center justify-between gap-2 text-2xs text-faint">
            <span>{{ t('admin.overview.pulseFooter', { n: compactNumber(totals?.new_actions_in_range) }) }}</span>
            <span>{{ t('admin.overview.updated', { stamp: utcStamp(dashboard?.calculated_at) }) }}</span>
          </div>
        </template>
      </ConsolePanel>

      <ConsolePanel :title="t('admin.overview.attentionTitle')" :note="t('admin.overview.attentionNote')">
        <ul class="space-y-1.5">
          <li>
            <RouterLink
              to="/admin/accounts"
              class="flex items-center justify-between gap-3 rounded-chip bg-base-100/40 px-3 py-2.5 transition-colors hover:bg-base-100/70"
            >
              <span class="text-xs text-dim">{{ t('admin.overview.attentionRestricted') }}</span>
              <span class="text-sm font-semibold tabular-nums text-warning">
                {{ compactNumber(totals?.restricted_accounts) }}
              </span>
            </RouterLink>
          </li>
          <li>
            <RouterLink
              to="/admin/audit"
              class="flex items-center justify-between gap-3 rounded-chip bg-base-100/40 px-3 py-2.5 transition-colors hover:bg-base-100/70"
            >
              <span class="text-xs text-dim">{{ t('admin.overview.attentionPunishments') }}</span>
              <span class="text-sm font-semibold tabular-nums text-base-content">
                {{ compactNumber(totals?.new_punishments_in_range) }}
              </span>
            </RouterLink>
          </li>
          <li v-if="ticketsEnabled">
            <RouterLink
              to="/admin/tickets"
              class="flex items-center justify-between gap-3 rounded-chip bg-base-100/40 px-3 py-2.5 transition-colors hover:bg-base-100/70"
            >
              <span class="text-xs text-dim">{{ t('admin.overview.attentionTickets') }}</span>
              <span class="text-right text-2xs tabular-nums text-base-content">
                {{
                  openTickets === null || progressTickets === null
                    ? t('admin.overview.unavailable')
                    : t('admin.overview.attentionTicketsValue', {
                        open: openTickets ?? 0,
                        progress: progressTickets ?? 0,
                      })
                }}
              </span>
            </RouterLink>
          </li>
          <li>
            <RouterLink
              to="/admin/cache"
              class="flex items-center justify-between gap-3 rounded-chip bg-base-100/40 px-3 py-2.5 transition-colors hover:bg-base-100/70"
            >
              <span class="text-xs text-dim">{{ t('admin.overview.attentionCache') }}</span>
              <span class="text-right text-2xs tabular-nums">
                <span v-if="cache" class="text-success">
                  {{ t('admin.overview.attentionCacheOk', { ratio: cacheRatio }) }}
                </span>
                <span v-else class="text-warning">
                  {{ t('admin.overview.attentionCacheDown') }}
                </span>
              </span>
            </RouterLink>
          </li>
        </ul>

        <p class="voice mt-4 text-[12px] text-faint">
          {{ t('admin.overview.attentionHint') }}
        </p>
      </ConsolePanel>
    </div>

    <div class="mt-6 grid gap-6 xl:grid-cols-[minmax(0,1fr)_350px]">
      <ConsolePanel
        :title="t('admin.overview.geographyTitle')"
        :note="t('admin.overview.geographyNote')"
      >
        <p v-if="!topCountries.length" class="voice py-6 text-[12px]">
          {{ t('admin.overview.geographyEmpty') }}
        </p>
        <ul v-else class="space-y-3">
          <li v-for="country in topCountries" :key="country.label">
            <div class="flex items-baseline justify-between gap-3 text-xs">
              <span class="truncate text-dim">{{ country.label }}</span>
              <span class="shrink-0 tabular-nums text-faint">
                {{ compactNumber(country.count) }}
              </span>
            </div>
            <div class="mt-1.5 h-[3px] w-full overflow-hidden rounded-full bg-base-300/60">
              <div
                class="h-full rounded-full bg-primary/75"
                :style="{ width: `${(country.count / largestCountry) * 100}%` }"
              />
            </div>
          </li>
        </ul>

        <template #footer>
          <div class="flex flex-wrap items-center justify-between gap-2 text-2xs text-faint">
            <span>{{ t('admin.overview.countriesReporting', { n: geographyTotal }) }}</span>
            <RouterLink to="/admin/geography" class="link-quiet">
              {{ t('admin.overview.openMap') }}
            </RouterLink>
          </div>
        </template>
      </ConsolePanel>

      <ConsolePanel :title="t('admin.overview.service')" :note="t('admin.overview.serviceNote')">
        <dl class="space-y-1.5 text-xs">
          <div class="flex items-center justify-between rounded-chip bg-base-100/40 px-3 py-2">
            <dt class="text-faint">{{ t('admin.overview.cacheHitRatio') }}</dt>
            <dd :class="cache ? 'text-success' : 'text-warning'">
              {{ cache ? cacheRatio : t('admin.overview.unavailable') }}
            </dd>
          </div>
          <div class="flex items-center justify-between rounded-chip bg-base-100/40 px-3 py-2">
            <dt class="text-faint">{{ t('admin.overview.cacheMemory') }}</dt>
            <dd class="tabular-nums text-dim">
              {{ cache ? bytes(cache.used_memory_bytes) : '—' }}
            </dd>
          </div>
          <div class="flex items-center justify-between rounded-chip bg-base-100/40 px-3 py-2">
            <dt class="text-faint">{{ t('admin.overview.commands') }}</dt>
            <dd class="tabular-nums text-dim">
              {{ cache ? compactNumber(cache.total_commands_processed) : '—' }}
            </dd>
          </div>
          <div class="flex items-center justify-between rounded-chip bg-base-100/40 px-3 py-2">
            <dt class="text-faint">{{ t('admin.overview.evicted') }}</dt>
            <dd class="tabular-nums text-dim">
              {{ cache ? compactNumber(cache.evicted_keys) : '—' }}
            </dd>
          </div>
          <div class="flex items-center justify-between rounded-chip bg-base-100/40 px-3 py-2">
            <dt class="text-faint">{{ t('admin.overview.expired') }}</dt>
            <dd class="tabular-nums text-dim">
              {{ cache ? compactNumber(cache.expired_keys) : '—' }}
            </dd>
          </div>
        </dl>
      </ConsolePanel>
    </div>
  </div>
</template>
