<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { WarningAlt16 } from '@carbon/icons-vue'
import { useRouter } from 'vue-router'

import { useSessionStore } from '@/stores/session'
import { useNoticeStore } from '@/stores/notice'
import { accountApi, statusApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { AccountStatus, Profile } from '@/lib/api/types'
import { age, utcStamp } from '@/lib/format'
import { installMediaElements } from '@/lib/media'
import { pickImage } from '@/lib/picker'
import PageHeader from '@/components/PageHeader.vue'
import AccountNav from '@/components/AccountNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import TextField from '@/components/TextField.vue'

// Register the shared element library before the first render.
installMediaElements()

const { t } = useI18n()
const session = useSessionStore()
const notice = useNoticeStore()

const form = ref({
  first_name: '',
  middle_name: '',
  last_name: '',
  pronouns: '',
  location: '',
  time_zone: '',
  bio: '',
})

const saving = ref(false)
const editing = ref(false)
const artBusy = ref<'picture' | 'background' | null>(null)
const deleteOpen = ref(false)
const deleteConfirm = ref('')
const deleting = ref(false)
const deleteError = ref('')
const router = useRouter()

const currentStatus = ref<AccountStatus | null>(null)
const statusLabel = ref('')
const statusSymbol = ref('')
const statusBusy = ref(false)

async function loadStatus() {
  try {
    currentStatus.value = await statusApi.mine()
    statusLabel.value = currentStatus.value?.label ?? ''
    statusSymbol.value = currentStatus.value?.symbol ?? ''
  } catch {
    currentStatus.value = null
  }
}

async function saveStatus() {
  statusBusy.value = true
  try {
    const payload = {
      attitude: currentStatus.value?.attitude ?? 0,
      type: currentStatus.value?.type ?? 0,
      is_automated: false,
      label: statusLabel.value.trim() || null,
      symbol: statusSymbol.value.trim() || null,
    }
    currentStatus.value = currentStatus.value
      ? await statusApi.update(payload)
      : await statusApi.create(payload)
    notice.ok(t('account.noticeStatusSaved'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    statusBusy.value = false
  }
}

async function clearStatus() {
  statusBusy.value = true
  try {
    await statusApi.clear()
    currentStatus.value = null
    statusLabel.value = ''
    statusSymbol.value = ''
    notice.ok(t('account.noticeStatusCleared'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    statusBusy.value = false
  }
}

const profile = computed<Profile | undefined>(() => session.account?.profile)

const displayName = computed(() => {
  const value = profile.value
  if (!value) return session.account?.name ?? '—'
  const parts = [value.first_name, value.middle_name, value.last_name].filter(Boolean)
  return parts.length ? parts.join(' ') : (session.account?.name ?? '—')
})

const completion = computed(() => {
  const value = profile.value
  if (!value) return 0
  const fields = [
    value.first_name,
    value.last_name,
    value.bio,
    value.location,
    value.pronouns,
    value.birthday,
  ]
  return Math.round((fields.filter(Boolean).length / fields.length) * 100)
})

function loadForm() {
  const value = profile.value
  form.value = {
    first_name: value?.first_name ?? '',
    middle_name: value?.middle_name ?? '',
    last_name: value?.last_name ?? '',
    pronouns: value?.pronouns ?? '',
    location: value?.location ?? '',
    time_zone: value?.time_zone ?? '',
    bio: value?.bio ?? '',
  }
}

async function save() {
  saving.value = true
  try {
    await accountApi.updateProfile({
      first_name: form.value.first_name,
      middle_name: form.value.middle_name,
      last_name: form.value.last_name,
      pronouns: form.value.pronouns,
      location: form.value.location,
      time_zone: form.value.time_zone,
      bio: form.value.bio,
    })
    await session.refreshAccount()
    editing.value = false
    notice.ok(t('account.noticeSaved'))
  } catch (caught) {
    notice.fail(caught instanceof StargateError ? caught.message : t('account.errorSave'))
  } finally {
    saving.value = false
  }
}

function cancel() {
  loadForm()
  editing.value = false
}

/**
 * Profile art is a Drive reference, not an upload: the picker hands back a
 * file id and the profile patch stores it. Saving immediately rather than
 * through the form is deliberate — the picture is one visible object, and a
 * deferred id would let the form's Cancel silently discard it.
 */
async function chooseArt(kind: 'picture' | 'background') {
  artBusy.value = kind
  try {
    const file = await pickImage({
      title: t(kind === 'picture' ? 'account.choosePicture' : 'account.chooseBackground'),
      description: t('account.chooseArtHint'),
      height: kind === 'background' ? 600 : 560,
    })
    if (!file) return
    await accountApi.updateProfile(
      kind === 'picture' ? { picture_id: file.id } : { background_id: file.id },
    )
    await session.refreshAccount()
    notice.ok(t(kind === 'picture' ? 'account.pictureUpdated' : 'account.backgroundUpdated'))
  } catch (caught) {
    notice.fail(caught instanceof StargateError ? caught.message : t('account.errorArt'))
  } finally {
    artBusy.value = null
  }
}

async function clearArt(kind: 'picture' | 'background') {
  artBusy.value = kind
  try {
    await accountApi.updateProfile(kind === 'picture' ? { picture_id: '' } : { background_id: '' })
    await session.refreshAccount()
    notice.ok(t(kind === 'picture' ? 'account.pictureCleared' : 'account.backgroundCleared'))
  } catch (caught) {
    notice.fail(caught instanceof StargateError ? caught.message : t('account.errorArt'))
  } finally {
    artBusy.value = null
  }
}

function openDelete() {
  deleteConfirm.value = ''
  deleteError.value = ''
  deleteOpen.value = true
}

function closeDelete() {
  if (deleting.value) return
  deleteOpen.value = false
}

async function deleteAccount() {
  if (deleteConfirm.value !== session.account?.name) return
  deleting.value = true
  deleteError.value = ''
  try {
    await accountApi.requestDeletion()
    session.clear()
    deleteOpen.value = false
    notice.ok(t('account.deleted'))
    await router.replace('/sign-in')
  } catch (caught) {
    deleteError.value = caught instanceof StargateError ? caught.message : t('account.deleteError')
  } finally {
    deleting.value = false
  }
}

onMounted(() => {
  loadForm()
  void loadStatus()
})
</script>

<template>
  <div>
    <PageHeader :title="t('account.title')" :description="t('account.description')">
      <template #actions>
        <button
          v-if="!editing"
          type="button"
          class="btn btn-primary btn-sm"
          @click="editing = true"
        >
          {{ t('account.editProfile') }}
        </button>
      </template>
    </PageHeader>

    <AccountNav />

    <div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_320px]">
      <div class="space-y-6">
        <ConsolePanel :title="t('account.liveStatus')">
          <form class="flex flex-wrap items-end gap-3" @submit.prevent="saveStatus">
            <TextField
              id="status-symbol"
              v-model="statusSymbol"
              root-class="w-24"
              :label="t('account.statusSymbol')"
              placeholder="✨"
            />
            <TextField
              id="status-label"
              v-model="statusLabel"
              root-class="min-w-[200px] flex-1"
              :label="t('account.statusLabel')"
              :placeholder="t('account.statusPlaceholder')"
            />
            <div class="flex items-center gap-2">
              <button type="submit" class="btn btn-primary btn-field" :disabled="statusBusy">
                {{ t('common.save') }}
              </button>
              <button
                v-if="currentStatus"
                type="button"
                class="btn btn-ghost btn-field text-error"
                :disabled="statusBusy"
                @click="clearStatus"
              >
                {{ t('common.clear') }}
              </button>
            </div>
          </form>
        </ConsolePanel>

        <!-- Profile art is a Drive reference: the picker chooses the file,
             the profile patch stores its id. -->
        <ConsolePanel :title="t('account.art')">
          <div class="grid gap-5 sm:grid-cols-[104px_minmax(0,1fr)]">
            <div class="space-y-3">
              <div
                class="grid h-[104px] w-[104px] place-items-center overflow-hidden rounded-card bg-base-300"
              >
                <!-- The picture is a Drive file id: sk-media resolves it and
                     draws an image, so this panel and every other art surface
                     share one renderer. -->
                <sk-media
                  v-if="profile?.picture?.id"
                  :file="profile.picture.id"
                  class="block h-full w-full"
                ></sk-media>
                <span v-else class="text-2xs text-faint">{{ t('account.noPicture') }}</span>
              </div>
              <div class="flex flex-wrap gap-1.5">
                <button
                  type="button"
                  class="btn btn-ghost btn-xs"
                  :disabled="artBusy !== null"
                  @click="chooseArt('picture')"
                >
                  {{ artBusy === 'picture' ? t('account.choosing') : t('account.choosePicture') }}
                </button>
                <button
                  v-if="profile?.picture"
                  type="button"
                  class="btn btn-ghost btn-xs text-dim hover:text-error"
                  :disabled="artBusy !== null"
                  @click="clearArt('picture')"
                >
                  {{ t('common.remove') }}
                </button>
              </div>
            </div>

            <div class="space-y-3">
              <div
                class="grid h-[104px] place-items-center overflow-hidden rounded-card bg-base-300"
              >
                <sk-media
                  v-if="profile?.background?.id"
                  :file="profile.background.id"
                  class="block h-full w-full"
                ></sk-media>
                <span v-else class="text-2xs text-faint">{{ t('account.noBackground') }}</span>
              </div>
              <div class="flex flex-wrap gap-1.5">
                <button
                  type="button"
                  class="btn btn-ghost btn-xs"
                  :disabled="artBusy !== null"
                  @click="chooseArt('background')"
                >
                  {{
                    artBusy === 'background' ? t('account.choosing') : t('account.chooseBackground')
                  }}
                </button>
                <button
                  v-if="profile?.background"
                  type="button"
                  class="btn btn-ghost btn-xs text-dim hover:text-error"
                  :disabled="artBusy !== null"
                  @click="clearArt('background')"
                >
                  {{ t('common.remove') }}
                </button>
              </div>
            </div>
          </div>
          <p class="mt-4 voice text-[12px] text-faint">{{ t('account.artHint') }}</p>
        </ConsolePanel>

        <ConsolePanel
          :title="t('account.identity')"
          :note="t('account.updated', { time: age(profile?.updated_at) })"
        >
          <dl>
            <div class="grid grid-cols-[132px_minmax(0,1fr)] gap-4 py-2.5 first:pt-0">
              <dt class="text-2xs uppercase tracking-[0.12em] text-faint">
                {{ t('account.name') }}
              </dt>
              <dd class="text-xs text-base-content">{{ session.account?.name }}</dd>
            </div>
            <div class="grid grid-cols-[132px_minmax(0,1fr)] gap-4 py-2.5">
              <dt class="text-2xs uppercase tracking-[0.12em] text-faint">
                {{ t('account.displayName') }}
              </dt>
              <dd class="text-xs text-base-content">{{ displayName }}</dd>
            </div>
            <div class="grid grid-cols-[132px_minmax(0,1fr)] gap-4 py-2.5">
              <dt class="text-2xs uppercase tracking-[0.12em] text-faint">
                {{ t('account.accountId') }}
              </dt>
              <dd class="break-all text-xs text-dim">{{ session.account?.id }}</dd>
            </div>
            <div class="grid grid-cols-[132px_minmax(0,1fr)] gap-4 py-2.5">
              <dt class="text-2xs uppercase tracking-[0.12em] text-faint">
                {{ t('account.status') }}
              </dt>
              <dd class="flex flex-wrap items-center gap-2 text-xs">
                <span class="chip">
                  <span
                    class="dot"
                    :class="session.account?.activated_at ? 'bg-success' : 'bg-warning'"
                  />
                  {{
                    session.account?.activated_at
                      ? t('account.activated')
                      : t('account.pendingActivation')
                  }}
                </span>
                <span v-if="session.account?.is_superuser" class="chip chip-active">
                  {{ t('account.platformAdmin') }}
                </span>
              </dd>
            </div>
            <div class="grid grid-cols-[132px_minmax(0,1fr)] gap-4 py-2.5">
              <dt class="text-2xs uppercase tracking-[0.12em] text-faint">
                {{ t('account.locale') }}
              </dt>
              <dd class="text-xs text-dim">
                {{ session.account?.language }} · {{ session.account?.region }}
              </dd>
            </div>
            <div class="grid grid-cols-[132px_minmax(0,1fr)] gap-4 py-2.5">
              <dt class="text-2xs uppercase tracking-[0.12em] text-faint">
                {{ t('account.memberSince') }}
              </dt>
              <dd class="text-xs text-dim">{{ utcStamp(session.account?.created_at) }}</dd>
            </div>
          </dl>
        </ConsolePanel>

        <ConsolePanel :title="t('account.profile')">
          <form v-if="editing" class="space-y-4" @submit.prevent="save">
            <div class="grid gap-4 sm:grid-cols-3">
              <TextField
                id="first_name"
                v-model="form.first_name"
                :label="t('account.firstName')"
              />
              <TextField
                id="middle_name"
                v-model="form.middle_name"
                :label="t('account.middleName')"
              />
              <TextField id="last_name" v-model="form.last_name" :label="t('account.lastName')" />
            </div>
            <div class="grid gap-4 sm:grid-cols-3">
              <TextField id="pronouns" v-model="form.pronouns" :label="t('account.pronouns')" />
              <TextField id="location" v-model="form.location" :label="t('account.location')" />
              <TextField
                id="time_zone"
                v-model="form.time_zone"
                :label="t('account.timeZone')"
                placeholder="UTC"
              />
            </div>
            <TextField
              id="bio"
              v-model="form.bio"
              as="textarea"
              :label="t('account.bio')"
              :rows="4"
            />

            <div class="mt-4 flex items-center gap-2">
              <button type="submit" class="btn btn-primary btn-sm" :disabled="saving">
                {{ saving ? t('common.saving') : t('account.saveProfile') }}
              </button>
              <button type="button" class="btn btn-ghost btn-sm" :disabled="saving" @click="cancel">
                {{ t('common.cancel') }}
              </button>
            </div>
          </form>

          <div v-else>
            <p class="max-w-2xl whitespace-pre-line text-xs leading-relaxed text-dim">
              {{ profile?.bio || t('account.noBio') }}
            </p>
            <dl class="mt-5 grid gap-x-6 gap-y-3 sm:grid-cols-2">
              <div class="flex justify-between pb-2 text-xs">
                <dt class="text-faint">{{ t('account.pronouns') }}</dt>
                <dd class="text-dim">{{ profile?.pronouns || '—' }}</dd>
              </div>
              <div class="flex justify-between pb-2 text-xs">
                <dt class="text-faint">{{ t('account.location') }}</dt>
                <dd class="text-dim">{{ profile?.location || '—' }}</dd>
              </div>
              <div class="flex justify-between pb-2 text-xs">
                <dt class="text-faint">{{ t('account.timeZone') }}</dt>
                <dd class="text-dim">{{ profile?.time_zone || '—' }}</dd>
              </div>
              <div class="flex justify-between pb-2 text-xs">
                <dt class="text-faint">{{ t('account.birthday') }}</dt>
                <dd class="text-dim">
                  {{ profile?.birthday ? utcStamp(profile.birthday).slice(0, 10) : '—' }}
                </dd>
              </div>
            </dl>
          </div>
        </ConsolePanel>
      </div>

      <div class="space-y-6">
        <ConsolePanel :title="t('account.completenessTitle')">
          <div class="flex items-baseline gap-2">
            <span class="text-3xl font-normal numeric text-base-content">{{ completion }}</span>
            <span class="text-2xs text-faint">{{ t('account.percent') }}</span>
          </div>
          <div class="mt-3 h-px w-full bg-line">
            <div class="h-px bg-primary" :style="{ width: `${completion}%` }" />
          </div>
          <p class="mt-3 voice text-[12px] text-faint">
            {{ t('account.completenessHint') }}
          </p>
        </ConsolePanel>

        <ConsolePanel :title="t('account.standing')">
          <dl class="space-y-3">
            <div class="flex items-baseline justify-between text-xs">
              <dt class="text-faint">{{ t('account.level') }}</dt>
              <dd class="tabular-nums text-dim">{{ profile?.level ?? 0 }}</dd>
            </div>
            <div class="flex items-baseline justify-between text-xs">
              <dt class="text-faint">{{ t('account.experience') }}</dt>
              <dd class="tabular-nums text-dim">{{ profile?.experience ?? 0 }}</dd>
            </div>
            <div class="flex items-baseline justify-between text-xs">
              <dt class="text-faint">{{ t('account.socialCredits') }}</dt>
              <dd class="tabular-nums text-dim">{{ profile?.social_credits ?? 0 }}</dd>
            </div>
            <div class="flex items-baseline justify-between text-xs">
              <dt class="text-faint">{{ t('account.perkLevel') }}</dt>
              <dd class="tabular-nums text-dim">{{ session.account?.perk_level ?? 0 }}</dd>
            </div>
          </dl>
        </ConsolePanel>

        <ConsolePanel :title="t('account.lastSeen')">
          <p class="text-xs text-dim">
            {{ t('account.lastSeenAgo', { time: age(profile?.last_seen_at) }) }}
          </p>
          <p class="mt-1 text-2xs text-faint">
            {{ t('account.lastSeenHint') }}
          </p>
          <p v-if="profile?.last_seen_at" class="mt-3 text-2xs text-faint">
            {{ utcStamp(profile.last_seen_at) }}
          </p>
        </ConsolePanel>

        <ConsolePanel :title="t('account.dangerZone')">
          <p class="voice text-[12px]">{{ t('account.dangerZoneHint') }}</p>
          <button type="button" class="btn btn-error btn-sm mt-4 w-full" @click="openDelete">
            {{ t('account.deleteAccount') }}
          </button>
        </ConsolePanel>
      </div>
    </div>

    <dialog
      v-if="deleteOpen"
      class="modal modal-open"
      aria-modal="true"
      aria-labelledby="delete-account-title"
    >
      <div class="modal-box max-w-md overflow-hidden p-0">
        <div class="bg-base-200/40 px-6 py-5">
          <h2 id="delete-account-title" class="flex items-center gap-1.5 text-sm text-base-content">
            <WarningAlt16 class="shrink-0 text-error" aria-hidden="true" />
            {{ t('account.deleteTitle') }}
          </h2>
        </div>
        <div class="px-6 py-5">
          <p class="voice">{{ t('account.deleteBody') }}</p>
          <TextField
            id="delete-confirm"
            v-model="deleteConfirm"
            root-class="mt-4"
            :label="t('account.deleteConfirmLabel', { name: session.account?.name })"
            autocomplete="off"
            spellcheck="false"
            :disabled="deleting"
            :invalid="Boolean(deleteError)"
            :hint="deleteError"
          />
        </div>
        <div class="flex items-center justify-end gap-2 bg-base-200/50 px-5 py-3">
          <button
            type="button"
            class="btn btn-ghost btn-xs"
            :disabled="deleting"
            @click="closeDelete"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-error btn-xs"
            :disabled="deleting || deleteConfirm !== session.account?.name"
            @click="deleteAccount"
          >
            {{ deleting ? t('common.loading') : t('account.deleteAction') }}
          </button>
        </div>
      </div>
      <button
        type="button"
        class="modal-backdrop bg-black/60"
        :aria-label="t('common.cancel')"
        @click="closeDelete"
      />
    </dialog>
  </div>
</template>
