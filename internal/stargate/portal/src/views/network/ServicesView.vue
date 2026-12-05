<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { probeServiceHealth } from '@/lib/api/services'
import {
  SOLAR_SERVICES,
  getServiceOrigin,
  setServiceOrigin,
  type SolarServiceId,
} from '@/lib/services'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'

const { t } = useI18n()
const notice = useNoticeStore()

type HealthState = { ok: boolean; status: number; latencyMs: number }

const origins = ref<Record<SolarServiceId, string>>({
  stargate: getServiceOrigin('stargate'),
  blade: getServiceOrigin('blade'),
  filesystem: getServiceOrigin('filesystem'),
  metoer: getServiceOrigin('metoer'),
  sphere: getServiceOrigin('sphere'),
  pulsar: getServiceOrigin('pulsar'),
  messager: getServiceOrigin('messager'),
})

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

async function saveOrigin(id: SolarServiceId) {
  setServiceOrigin(id, origins.value[id])
  notice.ok(t('network.noticeEndpointSaved', { service: id }))
  health.value = { ...health.value, [id]: await probeServiceHealth(id) }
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
        <form class="flex flex-wrap items-end gap-2.5" @submit.prevent="saveOrigin(svc.id)">
          <div class="min-w-[220px] flex-1">
            <label :for="`svc-${svc.id}`" class="field-label">
              {{ t('network.services.endpointLabel') }}
            </label>
            <input
              :id="`svc-${svc.id}`"
              v-model="origins[svc.id]"
              type="text"
              class="input w-full font-mono text-xs"
              placeholder="https://service.solian.app"
            />
          </div>
          <button type="submit" class="btn btn-primary btn-field">
            {{ t('common.save') }}
          </button>
        </form>
        </ConsolePanel>
      </template>
    </div>
  </div>
</template>
