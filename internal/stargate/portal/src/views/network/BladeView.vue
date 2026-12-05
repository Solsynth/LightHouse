<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { bladeApi } from '@/lib/api/services'
import type { RelayCatalogEntry } from '@/lib/api/types'
import { StargateError } from '@/lib/api/client'
import { bytes, compactNumber } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import DataBlock from '@/components/data/DataBlock.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const error = ref('')
const health = ref<unknown>(null)
const wsSummary = ref<unknown>(null)
const apiRelays = ref<RelayCatalogEntry[]>([])
const fileRelays = ref<RelayCatalogEntry[]>([])
const routes = ref<unknown>(null)
const siteConfig = ref<string | null>(null)

const relays = computed<RelayCatalogEntry[]>(() => {
  const merged = new Map<string, RelayCatalogEntry>()
  for (const relay of [...apiRelays.value, ...fileRelays.value]) {
    const existing = merged.get(relay.id)
    if (!existing) {
      merged.set(relay.id, relay)
      continue
    }
    merged.set(relay.id, {
      ...existing,
      ...relay,
      api: existing.api || relay.api,
      files: relay.files ?? existing.files,
      metrics: relay.metrics ?? existing.metrics,
      endpoint: existing.endpoint ?? relay.endpoint,
      port: existing.port ?? relay.port,
      region: relay.region || existing.region,
      weight: relay.weight || existing.weight,
      healthy: existing.healthy || relay.healthy,
    })
  }
  return [...merged.values()].sort((a, b) => a.id.localeCompare(b.id))
})

const relaySummary = computed(() => ({
  relays: relays.value.length,
  healthy: relays.value.filter((relay) => relay.healthy).length,
}))

const relayTotals = computed(() => {
  let down = 0
  let up = 0
  let cache = 0
  for (const relay of relays.value) {
    if (!relay.metrics) continue
    down += relay.metrics.bytes_down
    up += relay.metrics.bytes_up
    cache += relay.metrics.file_cache_bytes
  }
  return {
    files: relays.value.filter((relay) => relay.files?.enabled).length,
    down: bytes(down),
    up: bytes(up),
    cache: bytes(cache),
  }
})

function cachePercent(relay: RelayCatalogEntry): number {
  const maximum = relay.metrics?.file_cache_max_bytes ?? 0
  if (maximum <= 0) return 0
  return Math.min(100, Math.max(0, ((relay.metrics?.file_cache_bytes ?? 0) / maximum) * 100))
}

function formatUptime(seconds?: number): string {
  if (!seconds || seconds <= 0) return '—'
  if (seconds < 60) return `${Math.floor(seconds)}s`
  const days = Math.floor(seconds / 86_400)
  const hours = Math.floor((seconds % 86_400) / 3_600)
  const minutes = Math.floor((seconds % 3_600) / 60)
  if (days) return `${days}d ${hours}h`
  if (hours) return `${hours}h ${minutes}m`
  return `${minutes}m`
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [h, ws, rel, files, rt, cfg] = await Promise.all([
      bladeApi.health().catch(() => null),
      bladeApi.wsSummary().catch(() => null),
      bladeApi.relays().catch(() => null),
      bladeApi.fileRelays().catch(() => null),
      bladeApi.routes().catch(() => null),
      bladeApi.siteConfig().catch(() => null),
    ])
    health.value = h
    wsSummary.value = ws
    apiRelays.value = rel?.relays ?? []
    fileRelays.value = files?.relays ?? []
    routes.value = rt
    siteConfig.value = cfg
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function refresh() {
  await load()
  notice.ok(t('common.refresh'))
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader :title="t('network.blade.title')" :description="t('network.blade.description')">
      <template #actions>
        <button type="button" class="btn btn-outline btn-sm" @click="refresh">
          {{ t('common.refresh') }}
        </button>
      </template>
    </PageHeader>
    <AdminNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2]" />

    <div v-else class="grid gap-6 lg:grid-cols-2">
      <ConsolePanel :title="t('network.blade.healthTitle')">
        <DataBlock v-if="health" :data="health" />
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.blade.wsTitle')">
        <DataBlock v-if="wsSummary" :data="wsSummary" />
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel
        :title="t('network.blade.relaysTitle')"
        :note="t('network.blade.relaySummary', relaySummary)"
        class="lg:col-span-2"
      >
        <div v-if="relays.length" class="table-bleed overflow-x-auto">
          <table class="ledger">
            <thead>
              <tr>
                <th scope="col">{{ t('network.blade.relayColRelay') }}</th>
                <th scope="col">{{ t('network.blade.relayColCapabilities') }}</th>
                <th scope="col">{{ t('network.blade.relayColWeight') }}</th>
                <th scope="col">{{ t('network.blade.relayColUptime') }}</th>
                <th scope="col">{{ t('network.blade.relayColTraffic') }}</th>
                <th scope="col">{{ t('network.blade.relayColCache') }}</th>
                <th scope="col">{{ t('network.blade.relayColFiles') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="relay in relays" :key="relay.id">
                <td>
                  <p class="font-mono text-xs text-base-content">{{ relay.id }}</p>
                  <p class="text-2xs text-faint">{{ relay.region || '—' }}</p>
                  <a
                    v-if="relay.files?.base_url"
                    :href="relay.files.base_url"
                    target="_blank"
                    rel="noreferrer"
                    class="link-quiet break-all font-mono text-2xs"
                  >
                    {{ relay.files.base_url }}
                  </a>
                  <p v-else-if="relay.endpoint" class="font-mono text-2xs text-faint">
                    {{ relay.endpoint }}{{ relay.port ? `:${relay.port}` : '' }}
                  </p>
                </td>
                <td>
                  <div class="flex flex-wrap gap-1">
                    <span v-if="relay.api" class="chip">{{ t('network.blade.relayApi') }}</span>
                    <span v-if="relay.files?.enabled" class="chip">
                      {{ t('network.blade.relayFiles') }}
                    </span>
                    <span
                      class="chip"
                      :class="relay.healthy ? 'bg-success/15 text-success' : 'bg-error/15 text-error'"
                    >
                      {{
                        relay.healthy
                          ? t('network.blade.relayHealthy')
                          : t('network.blade.relayUnhealthy')
                      }}
                    </span>
                    <span
                      v-if="relay.files?.enabled"
                      class="chip"
                      :class="
                        relay.files.healthy
                          ? 'bg-success/15 text-success'
                          : 'bg-error/15 text-error'
                      "
                    >
                      {{
                        relay.files.healthy
                          ? t('network.blade.relayFilesHealthy')
                          : t('network.blade.relayFilesUnhealthy')
                      }}
                    </span>
                  </div>
                </td>
                <td class="text-xs tabular-nums text-dim">{{ relay.weight }}</td>
                <td class="text-2xs tabular-nums text-dim">
                  {{ relay.metrics ? formatUptime(relay.metrics.uptime_seconds) : '—' }}
                </td>
                <td>
                  <div v-if="relay.metrics" class="space-y-0.5 text-2xs tabular-nums">
                    <p>↓ {{ bytes(relay.metrics.bytes_down) }}</p>
                    <p class="text-faint">↑ {{ bytes(relay.metrics.bytes_up) }}</p>
                    <p class="text-faint">
                      {{
                        t('network.blade.relayConnections', {
                          active: relay.metrics.active,
                          accepted: relay.metrics.accepted,
                        })
                      }}
                    </p>
                  </div>
                  <span v-else class="text-2xs text-faint">
                    {{ t('network.blade.relayNoMetrics') }}
                  </span>
                </td>
                <td>
                  <div v-if="relay.metrics" class="min-w-36">
                    <div class="flex justify-between gap-3 text-2xs tabular-nums">
                      <span>{{ bytes(relay.metrics.file_cache_bytes) }}</span>
                      <span class="text-faint">
                        {{ bytes(relay.metrics.file_cache_max_bytes) }}
                      </span>
                    </div>
                    <div class="mt-1 h-[3px] bg-base-300">
                      <div
                        class="h-[3px] bg-primary/70"
                        :style="{ width: `${cachePercent(relay)}%` }"
                      />
                    </div>
                    <p class="mt-1 text-2xs text-faint">
                      {{
                        t('network.blade.relayCacheEntries', {
                          n: relay.metrics.file_cache_entries,
                        })
                      }}
                    </p>
                  </div>
                  <span v-else class="text-2xs text-faint">—</span>
                </td>
                <td>
                  <div v-if="relay.metrics" class="text-2xs tabular-nums">
                    <span class="text-success">{{ compactNumber(relay.metrics.file_hits) }}</span>
                    <span class="text-faint">
                      / {{ compactNumber(relay.metrics.file_misses) }}
                    </span>
                  </div>
                  <span v-else class="text-2xs text-faint">—</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-else class="text-xs text-faint">{{ t('common.none') }}</p>

        <template #footer>
          <p class="text-2xs text-faint">
            {{
              t('network.blade.relayTotals', {
                files: relayTotals.files,
                down: relayTotals.down,
                up: relayTotals.up,
                cache: relayTotals.cache,
              })
            }}
          </p>
        </template>
      </ConsolePanel>

      <ConsolePanel :title="t('network.blade.routesTitle')">
        <DataBlock v-if="routes" :data="routes" :limit="30" />
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel
        v-if="siteConfig"
        :title="t('network.blade.siteConfigTitle')"
        class="lg:col-span-2"
      >
        <a
          :href="siteConfig"
          target="_blank"
          rel="noreferrer"
          class="link-quiet break-all font-mono text-xs"
        >
          {{ siteConfig }}
        </a>
      </ConsolePanel>
    </div>
  </div>
</template>
