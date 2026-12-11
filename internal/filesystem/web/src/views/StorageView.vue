<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  ArrowRight16,
  ChartBar16,
  Checkmark16,
  Meter16,
  Renew16,
  StoragePool16,
  TrashCan16,
  WarningAlt16,
} from '@carbon/icons-vue'

import ConsolePanel from '@/components/ConsolePanel.vue'
import VolumePlatter from '@/components/VolumePlatter.vue'
import { formatBytes, formatCount, formatPercent } from '@/lib/format'
import { useVaultStore } from '@/stores/vault'

const { t } = useI18n()
const vault = useVaultStore()

const MiB = 1024 * 1024

const quota = computed(() => vault.quota)

const quotaRows = computed(() => {
  const source = quota.value
  if (!source) return []
  return [
    { label: t('storage.baseAllocation'), note: t('storage.plan'), mb: source.based_quota },
    { label: t('storage.levelingBonus'), note: t('storage.level'), mb: source.leveling_quota },
    { label: t('storage.perkAllocation'), note: t('storage.perks'), mb: source.perk_quota },
    { label: t('storage.addonQuota'), note: t('storage.purchased'), mb: source.extra_quota },
  ]
})

const totalQuotaMb = computed(() => quota.value?.total_quota ?? 0)
const averageObject = computed(() => (vault.fileCount > 0 ? vault.usedBytes / vault.fileCount : 0))
const poolTotal = computed(() => vault.poolRows.reduce((sum, row) => sum + row.bytes, 0))
const maxPool = computed(() => Math.max(1, ...vault.poolRows.map((row) => row.bytes)))
const maxGroup = computed(() => Math.max(1, ...vault.usageGroups.map((group) => group.usage_bytes)))
function poolWidth(bytes: number): string {
  return `${Math.max(1.5, (bytes / maxPool.value) * 100)}%`
}
function groupWidth(bytes: number): string {
  return `${Math.max(1.5, (bytes / maxGroup.value) * 100)}%`
}

function shareOfDrive(bytes: number): string {
  return formatPercent(bytes, vault.usedBytes || 1, 1)
}

function quotaWidth(mb: number): string {
  if (!totalQuotaMb.value) return '0%'
  return `${Math.max(0, (mb / totalQuotaMb.value) * 100)}%`
}

// The volume is the page's one number, so it arrives once: a short count to
// the current reading, then it only moves when the volume does.
const heroBytes = ref(0)
let heroFrame = 0

function settleVolume(target: number) {
  cancelAnimationFrame(heroFrame)
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    heroBytes.value = target
    return
  }
  const from = heroBytes.value
  const start = performance.now()
  const step = (now: number) => {
    const t = Math.min(1, (now - start) / 900)
    const eased = 1 - Math.pow(1 - t, 3)
    heroBytes.value = from + (target - from) * eased
    if (t < 1) heroFrame = requestAnimationFrame(step)
  }
  heroFrame = requestAnimationFrame(step)
}

onMounted(() => settleVolume(vault.usedBytes))
watch(
  () => vault.usedBytes,
  (next) => settleVolume(next),
)
onBeforeUnmount(() => cancelAnimationFrame(heroFrame))

const tight = computed(() => vault.usedFraction > 0.86)
</script>

<template>
  <div class="min-h-0 flex-1 overflow-y-auto scroll-region">
    <div class="px-4 pb-7 pt-5 md:px-7 md:pt-7">
      <header class="mb-5 flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 class="display-title text-[28px] leading-none text-base-content sm:text-[34px]">
            {{ t('storage.title') }}
          </h1>
          <p class="voice mt-2.5 max-w-[56ch]">{{ t('storage.description') }}</p>
        </div>
        <button
          class="btn btn-outline btn-sm"
          type="button"
          :disabled="vault.volumeLoading"
          :title="t('storage.refresh')"
          @click="vault.loadVolume()"
        >
          <Renew16 class="mr-1.5" :class="vault.volumeLoading ? 'animate-spin' : ''" />
          {{ t('storage.refreshAction') }}
        </button>
      </header>

      <div
        v-if="vault.volumeError"
        class="rise mb-3 flex items-start gap-2 rounded-[14px] bg-error/12 px-3.5 py-2.5 text-[11px] text-error"
      >
        <WarningAlt16 class="mt-0.5 size-3.5 shrink-0" />
        <div>
          <span class="font-medium">{{ t('storage.readingsIncomplete') }}</span>
          <span class="text-error/80"> {{ vault.volumeError }}</span>
        </div>
      </div>

      <!-- The volume is the page. One figure, one gauge, one capacity line. -->
      <section class="volume-hero p-5 sm:p-7">
        <div class="relative z-[1] grid items-center gap-7 lg:grid-cols-[minmax(0,1fr)_300px]">
          <div class="min-w-0">
            <p class="text-[11.5px] font-semibold text-faint">{{ t('storage.used') }}</p>
            <div
              class="display-title mt-2 text-[44px] leading-[0.95] tabular-nums text-base-content sm:text-[64px]"
            >
              {{ formatBytes(heroBytes) }}
            </div>
            <p class="mt-2.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[12.5px] text-dim">
              <span class="tabular-nums">
                {{
                  t('storage.ofQuota', {
                    percent: formatPercent(vault.usedBytes, vault.quotaBytes, 1),
                  })
                }}
              </span>
              <span class="tabular-nums">{{ formatBytes(vault.quotaBytes) }}</span>
            </p>

            <div class="meter mt-5 h-1.5 w-full max-w-[620px]">
              <div
                class="meter-fill"
                :class="tight ? 'is-warning' : ''"
                :style="{ '--fill': `${Math.min(100, Math.max(0, vault.usedFraction * 100))}%` }"
              />
            </div>

            <div class="mt-5 flex flex-wrap gap-x-8 gap-y-3">
              <div>
                <div class="text-[10.5px] text-faint">{{ t('storage.remaining') }}</div>
                <div class="mt-0.5 text-[15px] font-medium tabular-nums text-base-content">
                  {{ formatBytes(vault.remainingBytes) }}
                </div>
              </div>
              <div>
                <div class="text-[10.5px] text-faint">{{ t('storage.indexedFiles') }}</div>
                <div class="mt-0.5 text-[15px] font-medium tabular-nums text-base-content">
                  {{ formatCount(vault.fileCount) }}
                </div>
              </div>
              <div>
                <div class="text-[10.5px] text-faint">{{ t('storage.pools') }}</div>
                <div class="mt-0.5 text-[15px] font-medium tabular-nums text-base-content">
                  {{ vault.pools.length }}
                </div>
              </div>
              <div>
                <div class="text-[10.5px] text-faint">{{ t('storage.meanPayload') }}</div>
                <div class="mt-0.5 text-[15px] font-medium tabular-nums text-base-content">
                  {{ formatBytes(averageObject) }}
                </div>
              </div>
            </div>
          </div>

          <div class="justify-self-center lg:justify-self-end">
            <VolumePlatter size="lg" :legend="false" :detail="false" />
            <div class="mt-4 flex items-center justify-center gap-1.5 text-[11px] text-dim">
              <Checkmark16 class="size-3 text-success" />
              {{ t('storage.healthy') }}
            </div>
          </div>
        </div>
      </section>

      <div class="mt-3 grid gap-3 xl:grid-cols-[1.15fr_0.85fr]">
        <ConsolePanel
          :title="t('storage.usageGroups')"
          :note="t('storage.usageGroupsNote', { n: vault.usageGroups.length })"
          :icon="ChartBar16"
        >
          <div v-if="vault.usageGroups.length === 0" class="text-[11px] text-faint">
            {{ t('storage.noUsageGroups') }}
          </div>
          <div v-else class="flex flex-col gap-4">
            <div v-for="group in vault.usageGroups" :key="group.usage || '_untagged'">
              <div class="flex items-baseline justify-between gap-3 text-[12px]">
                <span class="truncate text-dim">
                  {{ group.usage || t('storage.usageUntagged') }}
                </span>
                <span class="tabular-nums text-base-content">
                  {{ formatBytes(group.usage_bytes) }}
                </span>
              </div>
              <div class="mt-2 flex items-center gap-3">
                <div class="meter flex h-1 flex-1">
                  <div class="meter-fill" :style="{ '--fill': groupWidth(group.usage_bytes) }" />
                </div>
                <span class="w-28 text-right text-[11px] tabular-nums text-faint">
                  {{ formatCount(group.file_count) }} · {{ shareOfDrive(group.usage_bytes) }}
                </span>
              </div>
            </div>
          </div>
        </ConsolePanel>

        <ConsolePanel
          :title="t('storage.allocation')"
          :note="t('storage.total', { size: formatBytes(totalQuotaMb * MiB) })"
          :icon="Meter16"
        >
          <div v-if="quotaRows.length === 0" class="text-[11px] text-faint">
            {{ t('storage.quotaUnavailable') }}
          </div>
          <div v-else class="flex flex-col gap-4">
            <div v-for="row in quotaRows" :key="row.label">
              <div class="flex items-baseline justify-between gap-3 text-[12px]">
                <span class="text-dim">{{ row.label }}</span>
                <span class="tabular-nums text-base-content">{{ formatBytes(row.mb * MiB) }}</span>
              </div>
              <div class="mt-2 flex items-center gap-3">
                <div class="meter flex h-1 flex-1">
                  <div class="meter-fill" :style="{ '--fill': quotaWidth(row.mb) }" />
                </div>
                <span class="w-10 text-right text-[11px] tabular-nums text-faint">
                  {{ formatPercent(row.mb, totalQuotaMb, 0) }}
                </span>
              </div>
            </div>

            <div
              class="flex items-baseline justify-between gap-3 rounded-[14px] bg-base-300/24 px-3.5 py-2.5 text-[12px]"
            >
              <span class="text-faint">{{ t('storage.totalQuota') }}</span>
              <span class="tabular-nums text-base-content">{{
                formatBytes(totalQuotaMb * MiB)
              }}</span>
            </div>
          </div>
        </ConsolePanel>
      </div>

      <ConsolePanel
        class="mt-3"
        :title="t('storage.pools')"
        :note="t('storage.poolsNote', { n: vault.pools.length, size: formatBytes(poolTotal) })"
        :icon="StoragePool16"
      >
        <div class="table-bleed overflow-x-auto">
          <table class="ledger min-w-[700px]">
            <thead>
              <tr>
                <th scope="col">{{ t('storage.pool') }}</th>
                <th scope="col">{{ t('storage.bucket') }}</th>
                <th scope="col">{{ t('storage.stored') }}</th>
                <th scope="col">{{ t('storage.share') }}</th>
                <th scope="col">{{ t('storage.multiplier') }}</th>
                <th scope="col">{{ t('storage.access') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in vault.poolRows" :key="row.pool.id">
                <td>
                  <div class="text-[12.5px] font-semibold text-base-content">
                    {{ row.pool.name }}
                  </div>
                  <div class="mt-0.5 text-[11px] text-faint">
                    {{ row.pool.description || t('storage.noDescription') }}
                  </div>
                </td>
                <td class="font-mono text-[11px] text-faint">
                  {{ row.pool.storage_config.bucket || '—' }}
                </td>
                <td>
                  <div class="text-[12px] tabular-nums text-dim">{{ formatBytes(row.bytes) }}</div>
                  <div class="meter mt-2 h-1 w-[110px]">
                    <div class="meter-fill" :style="{ '--fill': poolWidth(row.bytes) }" />
                  </div>
                </td>
                <td class="text-[11px] tabular-nums text-faint">{{ shareOfDrive(row.bytes) }}</td>
                <td class="text-[11px] tabular-nums text-faint">
                  ×{{ row.pool.billing_config.cost_multiplier ?? 1 }}
                </td>
                <td>
                  <span
                    class="text-[11px]"
                    :class="row.pool.policy_config.public_usable ? 'text-primary' : 'text-faint'"
                  >
                    {{
                      row.pool.policy_config.public_usable
                        ? t('storage.public')
                        : t('storage.private')
                    }}
                  </span>
                </td>
              </tr>
              <tr v-if="vault.poolRows.length === 0">
                <td colspan="6" class="py-8 text-center text-[11px] text-faint">
                  {{ t('storage.noPools') }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ConsolePanel>

      <div class="mt-3">
        <ConsolePanel :title="t('storage.reclaim')" :icon="TrashCan16" tone="danger">
          <div class="flex items-start gap-3">
            <div class="min-w-0">
              <h3 class="display-title text-[15px] text-base-content">
                {{ t('storage.reclaimTitle') }}
              </h3>
              <p class="voice mt-1 text-[12px]">{{ t('storage.reclaimBody') }}</p>
              <RouterLink
                to="/recycle"
                class="group mt-2.5 inline-flex items-center gap-1 text-[12px] text-primary transition-colors hover:text-base-content"
              >
                {{ t('storage.openRecycle') }}
                <ArrowRight16
                  class="size-3 transition-transform duration-200 group-hover:translate-x-0.5"
                />
              </RouterLink>
            </div>
          </div>
        </ConsolePanel>
      </div>
    </div>
  </div>
</template>
