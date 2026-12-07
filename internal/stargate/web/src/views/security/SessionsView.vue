<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Close16, Renew16, Security16, Time16 } from '@carbon/icons-vue'

import { useNoticeStore } from '@/stores/notice'
import { sessionApi, appApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { AuthSession, AuthorizedApp } from '@/lib/api/types'
import { describeAgent, place, relative, remaining, shortId, utcStamp } from '@/lib/format'
import { sessionTypeLabel } from '@/lib/enums'
import PageHeader from '@/components/PageHeader.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import ConfirmAction from '@/components/ConfirmAction.vue'
import IconButton from '@/components/IconButton.vue'
import SecurityNav from '@/components/SecurityNav.vue'
import TabBox from '@/components/TabBox.vue'
import type { Tab } from '@/components/tab'

const { t } = useI18n()
const notice = useNoticeStore()

const sessions = ref<AuthSession[]>([])
const authorizedApps = ref<AuthorizedApp[]>([])
const total = ref(0)
const loading = ref(true)
const error = ref('')
const pendingRevoke = ref<AuthSession | null>(null)
const busy = ref(false)
const activeTab = ref('login')

/** How many sessions one tab holds; the first tab is the account's own sign-ins. */
function tabKey(session: AuthSession): string {
  if (session.type === 0) return 'login'
  if (session.type === 3) return 'api'
  return session.app_id || session.client_id || session.audiences?.[0] || 'oauth'
}

const clientNames: Record<string, string> = {
  solian: 'Solian',
  'solar-network': 'Solian',
  groovybox: 'GroovyBox',
  maidkit: 'MaidKit',
}

/** A readable client name from the audience stored on the session. */
function clientName(key: string): string {
  if (key === 'login') return t('sessions.firstParty')
  if (key === 'oauth') return t('sessions.oauthApps')
  if (key === 'api') return t('sessions.apiKeys')
  const app = authorizedApps.value.find((entry) => entry.app_id === key)
  if (app?.app_name) return app.app_name
  const raw = key.replace(/^developer\.app:/, '')
  const known = clientNames[raw.toLowerCase()]
  if (known) return known
  if (/^[0-9a-f]{8,}(?:-[0-9a-f]{4,})*$/i.test(raw)) return t('sessions.oauthApps')
  return raw
    .split(/[-_.\s]+/)
    .filter(Boolean)
    .map((word) => word[0]!.toUpperCase() + word.slice(1))
    .join(' ')
}

const tabs = computed<Tab[]>(() => {
  const keys = new Set<string>(['login'])
  for (const session of sessions.value) keys.add(tabKey(session))
  const order = [...keys].filter((key) => key !== 'login' && key !== 'api').sort((a, b) =>
    clientName(a).localeCompare(clientName(b)),
  )
  if (keys.has('api')) order.push('api')
  return ['login', ...order].map((key) => ({ key, label: clientName(key) }))
})

const filtered = computed(() =>
  sessions.value.filter((session) => tabKey(session) === activeTab.value),
)

async function load() {
  loading.value = true
  error.value = ''
  try {
    // Sessions are few; one read keeps every client tab complete instead of
    // paging a list whose groups would split across pages. Authorized apps
    // supply the human names for the app ids the sessions carry.
    const [result, apps] = await Promise.all([
      sessionApi.list({ take: 200, offset: 0 }),
      appApi.authorized().catch(() => ({ items: [], total: 0 })),
    ])
    sessions.value = result.items
    authorizedApps.value = apps.items
    total.value = result.total
    if (!tabs.value.some((tab) => tab.key === activeTab.value)) activeTab.value = 'login'
    if (!filtered.value.length) {
      const next = tabs.value.find((tab) =>
        sessions.value.some((session) => tabKey(session) === tab.key),
      )
      if (next) activeTab.value = next.key
    }
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('sessions.errorLoad')
  } finally {
    loading.value = false
  }
}

async function revoke() {
  const target = pendingRevoke.value
  if (!target) return
  busy.value = true
  try {
    await sessionApi.revoke(target.id)
    notice.ok(t('sessions.noticeRevoked', { id: shortId(target.id) }))
    pendingRevoke.value = null
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('sessions.errorRevoke'))
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader :title="t('sessions.title')" :description="t('sessions.description')">
      <template #actions>
        <IconButton :label="t('common.refresh')" :disabled="loading" @click="load">
          <Renew16 aria-hidden="true" />
        </IconButton>
      </template>
    </PageHeader>

    <SecurityNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>

    <TabBox
      v-if="tabs.length > 1"
      :tabs="tabs"
      :active="activeTab"
      :label="t('sessions.tabsLabel')"
      @select="activeTab = $event"
    />

    <ConsolePanel
      :icon="Security16"
      :title="t('sessions.activeSessions')"
      :note="t('sessions.note', { total })"
    >
      <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2, 2, 2, 1]" header />

      <EmptyState
        v-else-if="!filtered.length"
        :icon="Time16"
        :title="t('sessions.activeSessions')"
        :body="t('sessions.empty')"
      />

      <div v-else class="table-bleed overflow-x-auto">
        <table class="ledger">
          <thead>
            <tr>
              <th scope="col">{{ t('sessions.client') }}</th>
              <th scope="col">{{ t('sessions.origin') }}</th>
              <th scope="col">{{ t('sessions.type') }}</th>
              <th scope="col">{{ t('sessions.granted') }}</th>
              <th scope="col">{{ t('common.expires') }}</th>
              <th scope="col">
                <span class="sr-only">{{ t('common.actions') }}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in filtered" :key="item.id">
              <td>
                <div class="flex items-center gap-2">
                  <span
                    class="dot"
                    :class="item.is_online ? 'bg-success' : 'bg-line'"
                    :title="item.is_online ? t('sessions.connectedNow') : t('common.offline')"
                  />
                  <span class="text-xs text-base-content">{{
                    describeAgent(item.user_agent)
                  }}</span>
                  <span v-if="item.is_current" class="chip text-primary">{{
                    t('sessions.thisBrowser')
                  }}</span>
                  <span v-if="item.trusted" class="chip chip-active">{{
                    t('sessions.trusted')
                  }}</span>
                  <span v-if="item.is_temporary" class="chip text-warning">{{
                    t('sessions.temporary')
                  }}</span>
                </div>
                <p class="mt-1 text-2xs text-faint" :title="item.id">{{ shortId(item.id) }}</p>
              </td>
              <td>
                <p class="text-xs text-dim">{{ item.ip_address || '—' }}</p>
                <p class="text-2xs text-faint">{{ place(item.location) }}</p>
              </td>
              <td class="text-xs text-dim">
                {{ sessionTypeLabel(item.type) || t('sessions.fallbackType') }}
                <p v-if="item.scopes.length" class="text-2xs text-faint">
                  {{ item.scopes.slice(0, 3).join(' ') }}
                </p>
              </td>
              <td class="text-xs text-dim" :title="utcStamp(item.last_granted_at)">
                {{ relative(item.last_granted_at) }}
              </td>
              <td class="text-xs text-dim">{{ remaining(item.expired_at) }}</td>
              <td>
                <IconButton
                  v-if="!item.is_current"
                  :label="t('sessions.revoke')"
                  tone="danger"
                  @click="pendingRevoke = item"
                >
                  <Close16 aria-hidden="true" />
                </IconButton>
                <span v-else class="text-2xs text-faint">—</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <template #footer>
        <span class="text-2xs text-faint">{{ t('sessions.footer') }}</span>
      </template>
    </ConsolePanel>

    <ConfirmAction
      v-if="pendingRevoke"
      :title="t('sessions.revokeTitle')"
      :body="t('sessions.revokeBody', { client: describeAgent(pendingRevoke.user_agent) })"
      :action="t('sessions.revokeAction')"
      tone="error"
      :busy="busy"
      @cancel="pendingRevoke = null"
      @confirm="revoke"
    />
  </div>
</template>
