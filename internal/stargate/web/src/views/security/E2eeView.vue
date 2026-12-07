<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Email16, Group16, Locked16 } from '@carbon/icons-vue'

import { e2eeApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { MlsEnvelope, MlsKeyPackageStatus } from '@/lib/api/types'
import { relative } from '@/lib/format'
import PageHeader from '@/components/PageHeader.vue'
import SecurityNav from '@/components/SecurityNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'

const { t } = useI18n()

const loading = ref(true)
const error = ref('')
const kpStatus = ref<MlsKeyPackageStatus | null>(null)
const envelopes = ref<MlsEnvelope[]>([])
const reshare = ref<Array<Record<string, unknown>>>([])

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [kp, envs, res] = await Promise.all([
      e2eeApi.kpStatus().catch(() => null),
      e2eeApi.pendingEnvelopes().catch(() => []),
      e2eeApi.reshareRequired().catch(() => []),
    ])
    kpStatus.value = kp
    envelopes.value = Array.isArray(envs) ? envs : []
    reshare.value = Array.isArray(res) ? res : []
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader :title="t('e2ee.title')" :description="t('e2ee.description')" />
    <SecurityNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="3" :columns="[3, 2]" />

    <div v-else class="space-y-6">
      <ConsolePanel :icon="Locked16" :title="t('e2ee.kpStatusTitle')">
        <div v-if="kpStatus" class="space-y-3 text-xs">
          <p :class="kpStatus.needs_more_kps ? 'text-warning' : 'text-success'">
            {{ kpStatus.needs_more_kps ? t('e2ee.needsMoreKps') : t('e2ee.kpsHealthy') }}
          </p>
          <div v-if="kpStatus.devices_needing_kps?.length" class="space-y-2">
            <div
              v-for="dev in kpStatus.devices_needing_kps"
              :key="dev.device_id"
              class="row-tile justify-between"
            >
              <span class="font-mono text-base-content">
                {{ dev.device_label || dev.device_id }}
              </span>
              <span class="font-mono text-2xs text-faint tabular-nums">
                {{ dev.available_count }}
              </span>
            </div>
          </div>
        </div>
        <p v-else class="text-xs text-faint">—</p>
      </ConsolePanel>

      <ConsolePanel :icon="Email16" :title="t('e2ee.pendingEnvelopesTitle')">
        <div v-if="envelopes.length" class="space-y-2">
          <div v-for="env in envelopes" :key="env.id" class="row-tile justify-between text-xs">
            <span class="font-mono text-base-content">{{ env.group_id || env.id }}</span>
            <span class="text-2xs text-faint">{{ relative(env.created_at) }}</span>
          </div>
        </div>
        <EmptyState
          v-else
          :icon="Email16"
          :title="t('e2ee.pendingEnvelopesTitle')"
          :body="t('e2ee.noPendingEnvelopes')"
        />
      </ConsolePanel>

      <ConsolePanel v-if="reshare.length" :icon="Group16" :title="t('e2ee.reshareTitle')">
        <p class="text-xs text-warning">{{ reshare.length }}</p>
      </ConsolePanel>
    </div>
  </div>
</template>
