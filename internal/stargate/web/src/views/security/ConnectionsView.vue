<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { Link16, Plug16, Unlink16, View16, ViewOff16 } from '@carbon/icons-vue'

import { useNoticeStore } from '@/stores/notice'
import { appApi, authApi } from '@/lib/api'
import { buildUrl, StargateError } from '@/lib/api/client'
import type { Connection } from '@/lib/api/types'
import { relative } from '@/lib/format'
import PageHeader from '@/components/PageHeader.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import IconButton from '@/components/IconButton.vue'
import ProviderMark from '@/components/ProviderMark.vue'
import SecurityNav from '@/components/SecurityNav.vue'
import { providerLabel } from '@/lib/providers'
import { MODULES } from '@/lib/modules'
import { useModulesStore } from '@/stores/modules'
import { deviceIdentity } from '@/lib/device'

const { t } = useI18n()
const notice = useNoticeStore()
const route = useRoute()
const router = useRouter()

const connections = ref<Connection[]>([])
const loading = ref(true)
const error = ref('')
const providers = ref<string[]>([])
const busy = ref(false)
const modules = useModulesStore()

const linked = computed(() => new Set(connections.value.map((c) => c.provider.toLowerCase())))

/** Providers the deployment serves that this account has no identity for. */
const connectable = computed(() =>
  providers.value.filter((provider) => !linked.value.has(provider)),
)

async function loadProviders() {
  if (!modules.hasAll([MODULES.social])) return
  try {
    providers.value = await authApi.providers()
  } catch {
    providers.value = []
  }
}

/**
 * Establish a connection: the same login endpoint with a non-login flow. The
 * server sees the session cookie, links the provider identity to this account
 * instead of signing in, and returns here with `linked={provider}`.
 */
function connectUrl(provider: string): string {
  return buildUrl(`/auth/login/${encodeURIComponent(provider)}`, {
    flow: 'connect',
    returnUrl: `/security/connections?linked=${encodeURIComponent(provider)}`,
    deviceId: deviceIdentity().id,
  })
}

/** Announce the link the redirect brought back, then clean the address. */
async function announceLink() {
  const provider = typeof route.query.linked === 'string' ? route.query.linked : ''
  if (!provider) return
  notice.ok(t('connections.noticeLinked', { provider: providerLabel(provider) }))
  await router.replace({ name: 'connections' })
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    connections.value = (await appApi.connections()) ?? []
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('connections.errorLoad')
  } finally {
    loading.value = false
  }
}

async function toggleVisibility(connection: Connection) {
  busy.value = true
  try {
    await appApi.setConnectionVisibility(connection.id, !connection.is_public)
    notice.ok(connection.is_public ? t('connections.noticeHidden') : t('connections.noticeShown'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('connections.errorVisibility'))
  } finally {
    busy.value = false
  }
}

async function removeConnection(connection: Connection) {
  busy.value = true
  try {
    await appApi.removeConnection(connection.id)
    notice.ok(t('connections.noticeRemoved'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('connections.errorRemove'))
  } finally {
    busy.value = false
  }
}

onMounted(async () => {
  await load()
  await announceLink()
  void loadProviders()
})
</script>

<template>
  <div>
    <PageHeader :title="t('connections.title')" :description="t('connections.description')" />

    <SecurityNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>

    <ConsolePanel
      :icon="Link16"
      :title="t('connections.panelTitle')"
      :note="loading ? undefined : t('connections.note', { n: connections.length })"
    >
      <LoadingSkeleton v-if="loading" variant="rows" :rows="3" />
      <EmptyState
        v-else-if="!connections.length"
        :icon="Link16"
        :title="t('connections.panelTitle')"
        :body="t('connections.empty')"
      />

      <ul v-else class="flex flex-col gap-2">
        <li v-for="connection in connections" :key="connection.id" class="row-tile">
          <span class="icon-tile" aria-hidden="true">
            <ProviderMark :provider="connection.provider" />
          </span>
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-xs text-base-content">{{
                providerLabel(connection.provider)
              }}</span>
              <span class="chip">{{ connection.provided_identifier }}</span>
              <span v-if="connection.is_public" class="chip">
                {{ t('connections.public') }}
              </span>
              <span v-if="connection.registered_at" class="chip chip-active">
                {{ t('connections.createdAccount') }}
              </span>
            </div>
            <p class="mt-1 text-2xs text-faint">
              {{ t('connections.lastUsedAt', { time: relative(connection.last_used_at) }) }}
            </p>
          </div>
          <div class="flex shrink-0 items-center gap-1">
            <IconButton
              :label="connection.is_public ? t('connections.hide') : t('connections.showPublicly')"
              :disabled="busy"
              @click="toggleVisibility(connection)"
            >
              <ViewOff16 v-if="connection.is_public" aria-hidden="true" />
              <View16 v-else aria-hidden="true" />
            </IconButton>
            <IconButton
              v-if="!connection.registered_at"
              :label="t('connections.unlink')"
              tone="danger"
              :disabled="busy"
              @click="removeConnection(connection)"
            >
              <Unlink16 aria-hidden="true" />
            </IconButton>
          </div>
        </li>
      </ul>
    </ConsolePanel>

    <ConsolePanel
      v-if="connectable.length"
      class="mt-4"
      :icon="Plug16"
      :title="t('connections.availableTitle')"
      :description="t('connections.availableIntro')"
      :note="t('connections.availableNote', { n: connectable.length })"
    >
      <div class="grid grid-cols-2 gap-2">
        <a
          v-for="provider in connectable"
          :key="provider"
          :href="connectUrl(provider)"
          class="btn bg-base-200/60 hover:bg-base-300"
          :aria-label="t('connections.establish', { provider: providerLabel(provider) })"
        >
          <ProviderMark :provider="provider" />
          {{ providerLabel(provider) }}
        </a>
      </div>
    </ConsolePanel>
  </div>
</template>
