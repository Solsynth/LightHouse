<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { probeServiceHealth } from '@/lib/api/services'
import { SOLAR_SERVICES, getServiceOrigin, type SolarServiceId } from '@/lib/services'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import CopyButton from '@/components/CopyButton.vue'

const { t } = useI18n()

type HealthState = { ok: boolean; status: number; latencyMs: number }

const endpoints = Object.fromEntries(
  SOLAR_SERVICES.map((svc) => [svc.id, getServiceOrigin(svc.id)]),
) as Record<SolarServiceId, string>

const health = ref<Partial<Record<SolarServiceId, HealthState>>>({})
const probing = ref(false)

async function probeAll() {
  probing.value = true
  try {
    const entries = await Promise.all(
      SOLAR_SERVICES.map(async (svc) => [svc.id, await probeServiceHealth(svc.id)] as const),
    )
    const next: Partial<Record<SolarServiceId, HealthState>> = {}
    for (const [id, state] of entries) next[id] = state
    health.value = next
  } finally {
    probing.value = false
  }
}

onMounted(probeAll)
</script>

<template>
  <div>
    <PageHeader
      :title="t('network.services.title')"
      :description="t('network.services.description')"
    >
      <template #actions>
        <button type="button" class="btn btn-outline btn-sm" :disabled="probing" @click="probeAll">
          {{ probing ? t('common.loading') : t('network.services.probeAll') }}
        </button>
      </template>
    </PageHeader>
    <AdminNav />

    <div class="grid gap-4 lg:grid-cols-2">
      <template v-for="svc in SOLAR_SERVICES" :key="svc.id">
        <ConsolePanel
          :title="svc.name"
          :note="
            health[svc.id]
              ? health[svc.id]!.ok
                ? `HTTP ${health[svc.id]!.status} · ${health[svc.id]!.latencyMs}ms`
                : `DOWN (${health[svc.id]!.status || 'network'})`
              : undefined
          "
        >
          <p class="mb-3 text-xs text-dim">{{ svc.role }}</p>
          <div>
            <p class="field-label">{{ t('network.services.endpointLabel') }}</p>
            <div class="flex items-center gap-2">
              <code
                class="min-w-0 flex-1 truncate rounded-chip bg-raised px-2.5 py-1.5 font-mono text-2xs text-dim"
                :title="endpoints[svc.id] || t('network.services.relative')"
              >
                {{ endpoints[svc.id] || t('network.services.relative') }}
              </code>
              <CopyButton v-if="endpoints[svc.id]" :value="endpoints[svc.id]" :label="svc.name" />
            </div>
          </div>
        </ConsolePanel>
      </template>
    </div>
  </div>
</template>
