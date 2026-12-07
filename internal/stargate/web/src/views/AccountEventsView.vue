<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Calendar16, Checkmark16, Gift16, Star16 } from '@carbon/icons-vue'

import { accountEventsApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { CalendarEvent, CheckInStatus, FortuneSaying, NotableDay } from '@/lib/api/types'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import AccountNav from '@/components/AccountNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')

const checkIn = ref<CheckInStatus | null>(null)
const fortune = ref<FortuneSaying | null>(null)
const events = ref<CalendarEvent[]>([])
const notableDays = ref<NotableDay[]>([])

/**
 * A local `datetime-local` value. Seeding the control with the current minute
 * is what makes its floating caption rise: an empty native date control draws
 * its own format hint on the value line, which the caption would sit on top of.
 */
function localDateTime(date = new Date()): string {
  const pad = (value: number) => String(value).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

const newEvent = ref({
  title: '',
  description: '',
  start_at: localDateTime(),
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [ci, fort, evs, days] = await Promise.all([
      accountEventsApi.checkInStatus().catch(() => null),
      accountEventsApi.randomFortune().catch(() => null),
      accountEventsApi.events({ take: 25 }).catch(() => []),
      accountEventsApi.notableDays().catch(() => []),
    ])
    checkIn.value = ci
    fortune.value = fort
    events.value = Array.isArray(evs) ? evs : []
    notableDays.value = Array.isArray(days) ? days : []
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function doCheckIn() {
  busy.value = true
  try {
    checkIn.value = await accountEventsApi.doCheckIn()
    notice.ok(t('events.noticeCheckedIn'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function refreshFortune() {
  try {
    fortune.value = await accountEventsApi.randomFortune()
  } catch {}
}

async function createEvent() {
  if (!newEvent.value.title.trim()) return
  busy.value = true
  try {
    await accountEventsApi.createEvent({
      title: newEvent.value.title.trim(),
      description: newEvent.value.description.trim() || undefined,
      start_at: newEvent.value.start_at || new Date().toISOString(),
    })
    newEvent.value = { title: '', description: '', start_at: localDateTime() }
    notice.ok(t('events.noticeEventCreated'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function deleteEvent(id: string) {
  busy.value = true
  try {
    await accountEventsApi.deleteEvent(id)
    notice.ok(t('events.noticeEventDeleted'))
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
    <PageHeader :title="t('events.title')" :description="t('events.description')" />
    <AccountNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2]" />

    <div v-else class="space-y-6">
      <div class="grid gap-6 md:grid-cols-2">
        <ConsolePanel :icon="Checkmark16" :title="t('events.checkInTitle')">
          <div class="flex items-center justify-between gap-4">
            <div class="text-xs">
              <p class="text-base-content">
                {{
                  checkIn?.checked_in_today || checkIn?.checked_in
                    ? t('events.checkedInToday')
                    : t('events.notCheckedIn')
                }}
              </p>
              <p class="mt-1 text-2xs text-faint">
                {{ t('events.streak') }}:
                <span class="font-mono text-dim">
                  {{ checkIn?.current_streak ?? checkIn?.streak ?? 0 }}
                </span>
              </p>
            </div>
            <button
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="busy || Boolean(checkIn?.checked_in_today || checkIn?.checked_in)"
              @click="doCheckIn"
            >
              {{ t('events.checkInAction') }}
            </button>
          </div>
        </ConsolePanel>

        <ConsolePanel :icon="Gift16" :title="t('events.fortuneTitle')">
          <div v-if="fortune" class="space-y-2 text-xs">
            <p class="text-base-content">“{{ fortune.content }}”</p>
            <div class="flex items-center justify-between text-2xs text-faint">
              <span>— {{ fortune.source || 'Solian' }}</span>
              <button type="button" class="btn btn-ghost btn-xs" @click="refreshFortune">
                {{ t('events.anotherFortune') }}
              </button>
            </div>
          </div>
          <EmptyState v-else :icon="Gift16" :title="t('events.fortuneTitle')">
            <button type="button" class="btn btn-ghost btn-xs" @click="refreshFortune">
              {{ t('events.anotherFortune') }}
            </button>
          </EmptyState>
        </ConsolePanel>
      </div>

      <ConsolePanel :icon="Calendar16" :title="t('events.calendarTitle')">
        <form class="mb-4 grid gap-3 sm:grid-cols-3" @submit.prevent="createEvent">
          <TextField
            id="event-title"
            v-model="newEvent.title"
            :label="t('events.eventTitle')"
          />
          <TextField
            id="event-start"
            v-model="newEvent.start_at"
            type="datetime-local"
            :label="t('events.eventStart')"
          />
          <div class="flex items-end">
            <button
              type="submit"
              class="btn btn-primary btn-field w-full"
              :disabled="busy || !newEvent.title.trim()"
            >
              {{ t('events.addEvent') }}
            </button>
          </div>
        </form>

        <div v-if="events.length" class="space-y-2">
          <div v-for="ev in events" :key="ev.id" class="row-tile">
            <span class="icon-tile">
              <Calendar16 aria-hidden="true" />
            </span>
            <div class="min-w-0 flex-1">
              <p class="text-xs font-medium text-base-content">{{ ev.title }}</p>
              <p class="text-2xs text-faint">{{ ev.start_at || '—' }}</p>
            </div>
            <button
              type="button"
              class="btn btn-ghost btn-xs text-error"
              :disabled="busy"
              @click="deleteEvent(ev.id)"
            >
              {{ t('common.delete') }}
            </button>
          </div>
        </div>
        <EmptyState
          v-else
          :icon="Calendar16"
          :title="t('events.calendarTitle')"
          :body="t('events.noEvents')"
        />
      </ConsolePanel>

      <ConsolePanel :icon="Star16" :title="t('events.notableDaysTitle')">
        <div v-if="notableDays.length" class="flex flex-wrap gap-2">
          <span v-for="day in notableDays" :key="day.id" class="chip text-2xs">
            {{ day.title || day.name }}
            <span v-if="day.date" class="text-faint">· {{ day.date }}</span>
          </span>
        </div>
        <EmptyState v-else :icon="Star16" :title="t('events.notableDaysTitle')" />
      </ConsolePanel>
    </div>
  </div>
</template>
