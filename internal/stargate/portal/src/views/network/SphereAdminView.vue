<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { sphereAdminApi } from '@/lib/api/services'
import { StargateError } from '@/lib/api/client'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')

const stats = ref<unknown>(null)
const posts = ref<Array<Record<string, unknown>>>([])
const publishers = ref<Array<Record<string, unknown>>>([])
const tags = ref<Array<Record<string, unknown>>>([])
const fedRules = ref<Array<Record<string, unknown>>>([])
const fedKeyStats = ref<unknown>(null)

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [st, po, pu, tg, fr, fks] = await Promise.all([
      sphereAdminApi.stats().catch(() => null),
      sphereAdminApi.posts({ take: 20 }).catch(() => []),
      sphereAdminApi.publishers({ take: 20 }).catch(() => []),
      sphereAdminApi.tags().catch(() => []),
      sphereAdminApi.fediverseRules().catch(() => []),
      sphereAdminApi.fediverseKeyStats().catch(() => null),
    ])
    stats.value = st
    posts.value = Array.isArray(po) ? po : []
    publishers.value = Array.isArray(pu) ? pu : []
    tags.value = Array.isArray(tg) ? tg : []
    fedRules.value = Array.isArray(fr) ? fr : []
    fedKeyStats.value = fks
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function deletePost(id: string) {
  busy.value = true
  try {
    await sphereAdminApi.deletePost(id)
    notice.ok(t('network.sphere.noticePostDeleted'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function togglePostLock(post: Record<string, unknown>) {
  const id = String(post.id ?? '')
  if (!id) return
  busy.value = true
  try {
    if (post.is_locked) await sphereAdminApi.unlockPost(id)
    else await sphereAdminApi.lockPost(id)
    notice.ok(t('network.sphere.noticeUpdated'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function toggleFedRule(id: string) {
  busy.value = true
  try {
    await sphereAdminApi.toggleFediverseRule(id)
    notice.ok(t('network.sphere.noticeUpdated'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function clearScrapCache() {
  busy.value = true
  try {
    await sphereAdminApi.invalidateScrapCache()
    notice.ok(t('network.sphere.noticeCacheCleared'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader :title="t('network.sphere.title')" :description="t('network.sphere.description')">
      <template #actions>
        <button
          type="button"
          class="btn btn-outline btn-sm"
          :disabled="busy"
          @click="clearScrapCache"
        >
          {{ t('network.sphere.clearScrapCache') }}
        </button>
      </template>
    </PageHeader>
    <AdminNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2]" />

    <div v-else class="space-y-6">
      <div class="grid gap-6 lg:grid-cols-2">
        <ConsolePanel :title="t('network.sphere.statsTitle')">
          <pre v-if="stats" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(stats, null, 2) }}</pre>
          <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
        </ConsolePanel>

        <ConsolePanel :title="t('network.sphere.fediverseKeysTitle')">
          <pre v-if="fedKeyStats" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(fedKeyStats, null, 2) }}</pre>
          <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
        </ConsolePanel>
      </div>

      <ConsolePanel :title="t('network.sphere.postsTitle')">
        <div v-if="posts.length" class="space-y-2">
          <div
            v-for="post in posts"
            :key="String(post.id)"
            class="flex flex-wrap items-center justify-between gap-2 rounded-chip bg-raised px-4 py-2.5 text-xs"
          >
            <div class="min-w-0 flex-1">
              <p class="truncate font-medium text-base-content">
                {{ post.title || post.description || post.id }}
              </p>
              <p class="font-mono text-2xs text-faint">{{ post.id }}</p>
            </div>
            <div class="flex items-center gap-1.5">
              <button
                type="button"
                class="btn btn-outline btn-xs"
                :disabled="busy"
                @click="togglePostLock(post)"
              >
                {{ post.is_locked ? t('network.sphere.unlock') : t('network.sphere.lock') }}
              </button>
              <button
                type="button"
                class="btn btn-ghost btn-xs text-error"
                :disabled="busy"
                @click="deletePost(String(post.id))"
              >
                {{ t('common.delete') }}
              </button>
            </div>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <div class="grid gap-6 lg:grid-cols-2">
        <ConsolePanel :title="t('network.sphere.publishersTitle')">
          <div v-if="publishers.length" class="space-y-2">
            <div
              v-for="pub in publishers"
              :key="String(pub.id || pub.name)"
              class="flex items-center justify-between rounded-chip bg-raised px-3.5 py-2.5 text-xs"
            >
              <span class="font-mono text-base-content">{{ pub.name || pub.nick || pub.id }}</span>
              <span class="text-2xs text-faint">{{ pub.type ?? '' }}</span>
            </div>
          </div>
          <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
        </ConsolePanel>

        <ConsolePanel :title="t('network.sphere.fediverseRulesTitle')">
          <div v-if="fedRules.length" class="space-y-2">
            <div
              v-for="rule in fedRules"
              :key="String(rule.id)"
              class="flex items-center justify-between rounded-chip bg-raised px-3.5 py-2.5 text-xs"
            >
              <span class="font-mono text-base-content">
                {{ rule.domain || rule.pattern || rule.id }}
              </span>
              <button
                type="button"
                class="btn btn-outline btn-xs"
                :disabled="busy"
                @click="toggleFedRule(String(rule.id))"
              >
                {{ t('network.sphere.toggle') }}
              </button>
            </div>
          </div>
          <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
        </ConsolePanel>
      </div>

      <ConsolePanel v-if="tags.length" :title="t('network.sphere.tagsTitle')">
        <div class="flex flex-wrap gap-2">
          <span v-for="tag in tags" :key="String(tag.slug || tag.id)" class="chip font-mono text-2xs">
            #{{ tag.slug || tag.name }}
          </span>
        </div>
      </ConsolePanel>
    </div>
  </div>
</template>
