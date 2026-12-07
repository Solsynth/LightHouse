<script setup lang="ts">
import { inject, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter, RouterLink } from 'vue-router'
import { Add16, ArrowLeft16, Attachment16 } from '@carbon/icons-vue'

import { ticketApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import { useNoticeStore } from '@/stores/notice'
import { ticketPriorityLabel, ticketTypeLabel } from '@/lib/enums'
import { shortId } from '@/lib/format'
import { pickFiles } from '@/lib/picker'
import type { PickerFile } from '@/lib/picker-types'
import {
  TICKET_PRIORITIES,
  TICKET_PRIORITY,
  TICKET_REFRESH,
  TICKET_TYPES,
  TICKET_TYPE,
} from '@/lib/tickets'
import TextField from '@/components/TextField.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import TicketAttachments from '@/components/tickets/TicketAttachments.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const notice = useNoticeStore()
const refresh = inject(TICKET_REFRESH, async () => {})

function initialType(): number {
  const value = Number(route.query.type)
  return (TICKET_TYPES as readonly number[]).includes(value) ? value : TICKET_TYPE.support
}

const title = ref('')
const content = ref('')
const type = ref(initialType())
const priority = ref<number>(TICKET_PRIORITY.medium)
const pendingFiles = ref<PickerFile[]>([])
const filesBusy = ref(false)
const busy = ref(false)
const error = ref('')

async function addFiles() {
  if (filesBusy.value) return
  filesBusy.value = true
  try {
    const picked = await pickFiles({
      title: t('support.new.attachFiles'),
      description: t('support.new.attachmentHint'),
    })
    const known = new Set(pendingFiles.value.map((file) => file.id))
    for (const file of picked) {
      if (!known.has(file.id)) {
        pendingFiles.value.push(file)
        known.add(file.id)
      }
    }
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : t('support.error.attach')
  } finally {
    filesBusy.value = false
  }
}

function removeFile(id: string) {
  pendingFiles.value = pendingFiles.value.filter((file) => file.id !== id)
}

async function submit() {
  const trimmedTitle = title.value.trim()
  const trimmedContent = content.value.trim()
  if (trimmedTitle.length < 3) {
    error.value = t('support.new.errorTitle')
    return
  }
  if (!trimmedContent) {
    error.value = t('support.new.errorContent')
    return
  }
  busy.value = true
  error.value = ''
  try {
    const ticket = await ticketApi.create({
      title: trimmedTitle,
      content: trimmedContent,
      type: type.value,
      priority: priority.value,
      file_ids: pendingFiles.value.map((file) => file.id),
    })
    notice.ok(t('support.notice.created', { id: shortId(ticket.id) }))
    await refresh()
    await router.replace({ name: 'support-ticket', params: { id: ticket.id } })
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('support.error.create')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div>
    <RouterLink :to="{ name: 'support' }" class="btn btn-quiet btn-xs -ml-2 mb-4 lg:hidden">
      <ArrowLeft16 aria-hidden="true" />
      {{ t('support.backToRequests') }}
    </RouterLink>

    <ConsolePanel
      class="mt-5"
      :icon="Add16"
      :title="t('support.new.title')"
      :description="t('support.new.description')"
    >
      <p v-if="error" class="note note-error mb-4">{{ error }}</p>

      <form @submit.prevent="submit">
        <TextField
          id="ticket-title"
          v-model="title"
          :label="t('support.new.fieldTitle')"
          :placeholder="t('support.new.titlePlaceholder')"
          :hint="t('support.new.titleHint')"
          maxlength="256"
          required
        />

        <div class="mt-4 grid gap-3 sm:grid-cols-2">
          <TextField
            id="ticket-type"
            v-model.number="type"
            as="select"
            :label="t('support.typeLabel')"
          >
            <option v-for="option in TICKET_TYPES" :key="option" :value="option">
              {{ ticketTypeLabel(option) }}
            </option>
          </TextField>

          <TextField
            id="ticket-priority"
            v-model.number="priority"
            as="select"
            :label="t('support.priorityLabel')"
          >
            <option v-for="option in TICKET_PRIORITIES" :key="option" :value="option">
              {{ ticketPriorityLabel(option) }}
            </option>
          </TextField>
        </div>

        <TextField
          id="ticket-content"
          v-model="content"
          root-class="mt-4"
          as="textarea"
          :rows="8"
          :label="t('support.new.content')"
          :placeholder="t('support.new.contentPlaceholder')"
          maxlength="16384"
          required
        />

        <TicketAttachments
          v-if="pendingFiles.length"
          :files="pendingFiles"
          removable
          class="mt-4"
          @remove="removeFile"
        />

        <div class="mt-4">
          <button
            type="button"
            class="btn btn-ghost btn-sm"
            :disabled="busy || filesBusy"
            @click="addFiles"
          >
            <Attachment16 aria-hidden="true" />
            {{ filesBusy ? t('support.new.attaching') : t('support.new.attachFiles') }}
          </button>
        </div>

        <div class="mt-5 flex flex-wrap items-center justify-end gap-2">
          <RouterLink :to="{ name: 'support' }" class="btn btn-ghost btn-sm">
            {{ t('support.new.cancel') }}
          </RouterLink>
          <button type="submit" class="btn btn-primary btn-sm" :disabled="busy">
            {{ busy ? t('support.new.creating') : t('support.new.create') }}
          </button>
        </div>
      </form>
    </ConsolePanel>
  </div>
</template>
