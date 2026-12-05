<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { accountRecordsApi, progressionApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { AdminBadge, ProgressionGrant, SocialCreditRecord } from '@/lib/api/types'
import { MODULES } from '@/lib/modules'
import { relative, utcStamp } from '@/lib/format'
import { useModulesStore } from '@/stores/modules'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import AccountNav from '@/components/AccountNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'

const { t } = useI18n()
const modules = useModulesStore()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')

const badges = ref<AdminBadge[]>([])
const leveling = ref<Record<string, unknown> | null>(null)
const credits = ref<Record<string, unknown> | null>(null)
const creditHistory = ref<SocialCreditRecord[]>([])
const achievements = ref<Array<Record<string, unknown>>>([])
const quests = ref<Array<Record<string, unknown>>>([])
const grants = ref<ProgressionGrant[]>([])

const hasRecords = computed(() => modules.hasAll([MODULES.accountRecords]))
const hasProgression = computed(() => modules.hasAll([MODULES.progression]))

async function load() {
  loading.value = true
  error.value = ''
  try {
    const tasks: Promise<unknown>[] = []
    if (hasRecords.value) {
      tasks.push(
        accountRecordsApi.badges().then((v) => (badges.value = v)).catch(() => {}),
        accountRecordsApi.leveling().then((v) => (leveling.value = v)).catch(() => {}),
        accountRecordsApi.credits().then((v) => (credits.value = v)).catch(() => {}),
        accountRecordsApi
          .creditsHistory({ take: 20 })
          .then((p) => (creditHistory.value = p.items))
          .catch(() => {}),
      )
    }
    if (hasProgression.value) {
      tasks.push(
        progressionApi.achievements().then((v) => (achievements.value = v)).catch(() => {}),
        progressionApi.quests().then((v) => (quests.value = v)).catch(() => {}),
        progressionApi
          .grants({ take: 20 })
          .then((p) => (grants.value = p.items))
          .catch(() => {}),
      )
    }
    await Promise.all(tasks)
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function activateBadge(id: string) {
  busy.value = true
  try {
    await accountRecordsApi.activateBadge(id)
    notice.ok(t('records.noticeBadgeActivated'))
    await load()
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
    <PageHeader :title="t('records.title')" :description="t('records.description')" />
    <AccountNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2]" />

    <div v-else class="space-y-6">
      <div v-if="leveling || credits" class="grid gap-3 sm:grid-cols-2">
        <div v-if="leveling" class="rounded-card bg-raised px-4 py-3">
          <p class="text-2xs text-faint">{{ t('records.levelingTitle') }}</p>
          <p class="mt-1 font-mono text-lg text-base-content tabular-nums">
            Lv. {{ leveling.level ?? 0 }}
            <span class="ml-2 text-xs text-dim">XP {{ leveling.experience ?? 0 }}</span>
          </p>
        </div>
        <div v-if="credits" class="rounded-card bg-raised px-4 py-3">
          <p class="text-2xs text-faint">{{ t('records.creditsTitle') }}</p>
          <p class="mt-1 font-mono text-lg text-base-content tabular-nums">
            {{ credits.score ?? credits.total ?? credits.credits ?? '—' }}
          </p>
        </div>
      </div>

      <ConsolePanel v-if="hasRecords" :title="t('records.badgesTitle')">
        <div v-if="badges.length" class="space-y-2">
          <div
            v-for="badge in badges"
            :key="badge.id"
            class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <div>
              <p class="font-medium text-base-content">
                {{ badge.label || badge.type }}
                <span class="ml-1.5 font-mono text-2xs text-faint">{{ badge.type }}</span>
              </p>
              <p v-if="badge.caption" class="mt-0.5 text-2xs text-dim">{{ badge.caption }}</p>
            </div>
            <button
              type="button"
              class="btn btn-outline btn-xs"
              :disabled="busy"
              @click="activateBadge(badge.id)"
            >
              {{ badge.activated_at ? t('records.activeBadge') : t('records.activateBadge') }}
            </button>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('records.noBadges') }}</p>
      </ConsolePanel>

      <ConsolePanel v-if="hasProgression" :title="t('records.achievementsTitle')">
        <div v-if="achievements.length" class="grid gap-2.5 sm:grid-cols-2">
          <div
            v-for="(item, idx) in achievements"
            :key="String(item.identifier ?? idx)"
            class="rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <p class="font-medium text-base-content">
              {{ item.title ?? (item.definition as Record<string, unknown>)?.title ?? item.identifier }}
            </p>
            <p class="mt-0.5 text-2xs text-dim">
              {{ item.summary ?? (item.definition as Record<string, unknown>)?.summary ?? '' }}
            </p>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('records.noAchievements') }}</p>
      </ConsolePanel>

      <ConsolePanel v-if="hasProgression" :title="t('records.questsTitle')">
        <div v-if="quests.length" class="space-y-2">
          <div
            v-for="(item, idx) in quests"
            :key="String(item.identifier ?? idx)"
            class="rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <p class="font-medium text-base-content">
              {{ item.title ?? (item.definition as Record<string, unknown>)?.title ?? item.identifier }}
            </p>
            <p class="mt-0.5 text-2xs text-dim">
              {{ item.summary ?? (item.definition as Record<string, unknown>)?.summary ?? '' }}
            </p>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('records.noQuests') }}</p>
      </ConsolePanel>

      <ConsolePanel v-if="hasProgression && grants.length" :title="t('records.grantsTitle')">
        <div class="space-y-2">
          <div
            v-for="grant in grants"
            :key="grant.id"
            class="flex flex-wrap items-center justify-between gap-2 rounded-chip bg-raised px-4 py-2.5 text-xs"
          >
            <div>
              <span class="font-medium text-base-content">{{ grant.definition_title }}</span>
              <span class="ml-2 font-mono text-2xs text-faint">{{ grant.definition_type }}</span>
            </div>
            <span class="text-2xs text-faint" :title="utcStamp(grant.created_at)">
              +{{ grant.reward.experience }} XP · {{ relative(grant.created_at) }}
            </span>
          </div>
        </div>
      </ConsolePanel>

      <ConsolePanel v-if="hasRecords && creditHistory.length" :title="t('records.creditsHistoryTitle')">
        <div class="space-y-2">
          <div
            v-for="rec in creditHistory"
            :key="rec.id"
            class="flex flex-wrap items-center justify-between gap-2 rounded-chip bg-raised px-4 py-2.5 text-xs"
          >
            <div>
              <span class="font-mono tabular-nums" :class="rec.delta >= 0 ? 'text-success' : 'text-error'">
                {{ rec.delta >= 0 ? `+${rec.delta}` : rec.delta }}
              </span>
              <span class="ml-2 text-dim">{{ rec.reason || rec.reason_type }}</span>
            </div>
            <span class="text-2xs text-faint" :title="utcStamp(rec.created_at)">
              {{ relative(rec.created_at) }}
            </span>
          </div>
        </div>
      </ConsolePanel>
    </div>
  </div>
</template>
