<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { accountEventsApi, adminApi } from '@/lib/api'
import type { NfcTag, NotableDay } from '@/lib/api/types'
import { MODULES } from '@/lib/modules'
import { useModulesStore } from '@/stores/modules'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()
const modules = useModulesStore()
const notice = useNoticeStore()

const busy = ref(false)
const nfcTags = ref<NfcTag[]>([])
const notableDays = ref<NotableDay[]>([])
const steamAccount = ref('')
const newDayTitle = ref('')
const newDayDate = ref('')

const hasNfc = computed(() => modules.hasAll([MODULES.nfc]))
const hasEvents = computed(() => modules.hasAll([MODULES.accountEvents]))
const hasPresence = computed(() => modules.hasAll([MODULES.presenceProviders]))

async function load() {
  const tasks: Promise<unknown>[] = []
  if (hasNfc.value) {
    tasks.push(
      adminApi.nfcTags({ take: 25 }).then((p) => (nfcTags.value = p.items)).catch(() => {}),
    )
  }
  if (hasEvents.value) {
    tasks.push(
      accountEventsApi.notableDays().then((d) => (notableDays.value = d)).catch(() => {}),
    )
  }
  await Promise.all(tasks)
}

async function scanSteamAll() {
  busy.value = true
  try {
    await adminApi.steamScanAll()
    notice.ok(t('admin.modules.noticeSteamScanned'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function scanSteamAccount() {
  if (!steamAccount.value.trim()) return
  busy.value = true
  try {
    await adminApi.steamScanAccount(steamAccount.value.trim())
    steamAccount.value = ''
    notice.ok(t('admin.modules.noticeSteamScanned'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function createNotableDay() {
  if (!newDayTitle.value.trim()) return
  busy.value = true
  try {
    await adminApi.createNotableDay({
      title: newDayTitle.value.trim(),
      date: newDayDate.value.trim() || undefined,
    })
    newDayTitle.value = ''
    newDayDate.value = ''
    notice.ok(t('admin.modules.noticeDayCreated'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function deleteNotableDay(id: string) {
  busy.value = true
  try {
    await adminApi.deleteNotableDay(id)
    notice.ok(t('admin.modules.noticeDayDeleted'))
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
    <PageHeader
      :title="t('admin.modules.title')"
      :description="t('admin.modules.description')"
    />
    <AdminNav />

    <div class="space-y-6">
      <ConsolePanel :title="t('admin.modules.mountedTitle')">
        <div class="flex flex-wrap gap-2">
          <span v-for="mod in modules.enabled" :key="mod" class="chip font-mono text-2xs">
            {{ mod }}
          </span>
        </div>
        <div v-if="modules.capabilities.length" class="mt-4">
          <p class="mb-2 text-2xs uppercase tracking-[0.12em] text-faint">
            {{ t('admin.modules.capabilitiesTitle') }}
          </p>
          <div class="flex flex-wrap gap-1.5">
            <span
              v-for="cap in modules.capabilities"
              :key="cap"
              class="chip font-mono text-2xs text-dim"
            >
              {{ cap }}
            </span>
          </div>
        </div>
      </ConsolePanel>

      <ConsolePanel v-if="hasPresence" :title="t('admin.modules.presenceTitle')">
        <div class="flex flex-wrap items-end gap-3">
          <TextField
            id="steam-account"
            v-model="steamAccount"
            root-class="min-w-[200px] flex-1"
            :label="t('admin.modules.steamAccount')"
          />
          <button
            type="button"
            class="btn btn-outline btn-field"
            :disabled="busy || !steamAccount.trim()"
            @click="scanSteamAccount"
          >
            {{ t('admin.modules.scanAccount') }}
          </button>
          <button
            type="button"
            class="btn btn-primary btn-field"
            :disabled="busy"
            @click="scanSteamAll"
          >
            {{ t('admin.modules.scanAll') }}
          </button>
        </div>
      </ConsolePanel>

      <ConsolePanel v-if="hasEvents" :title="t('admin.modules.notableDaysTitle')">
        <form class="mb-4 grid gap-3 sm:grid-cols-3" @submit.prevent="createNotableDay">
          <TextField
            id="nd-title"
            v-model="newDayTitle"
            :label="t('events.eventTitle')"
          />
          <TextField
            id="nd-date"
            v-model="newDayDate"
            placeholder="YYYY-MM-DD"
            :label="t('admin.modules.date')"
          />
          <div class="flex items-end">
            <button
              type="submit"
              class="btn btn-primary btn-field w-full"
              :disabled="busy || !newDayTitle.trim()"
            >
              {{ t('events.addEvent') }}
            </button>
          </div>
        </form>
        <div v-if="notableDays.length" class="space-y-2">
          <div
            v-for="day in notableDays"
            :key="day.id"
            class="flex items-center justify-between rounded-chip bg-raised px-4 py-2.5 text-xs"
          >
            <span>{{ day.title || day.name }} <span class="text-2xs text-faint">{{ day.date }}</span></span>
            <button
              type="button"
              class="btn btn-ghost btn-xs text-error"
              :disabled="busy"
              @click="deleteNotableDay(day.id)"
            >
              {{ t('common.delete') }}
            </button>
          </div>
        </div>
      </ConsolePanel>

      <ConsolePanel v-if="hasNfc" :title="t('admin.modules.nfcTitle')">
        <div v-if="nfcTags.length" class="space-y-2">
          <div
            v-for="tag in nfcTags"
            :key="tag.id"
            class="flex items-center justify-between rounded-chip bg-raised px-4 py-2.5 text-xs"
          >
            <span class="font-mono text-base-content">{{ tag.uid || tag.tag_uid || tag.id }}</span>
            <span class="text-2xs text-faint">{{ tag.label || tag.account_id || '—' }}</span>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('tools.noNfcTags') }}</p>
      </ConsolePanel>
    </div>
  </div>
</template>
