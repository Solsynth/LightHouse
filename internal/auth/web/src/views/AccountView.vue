<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Camera16,
  Edit16,
  Star16,
  Time16,
  User16,
  UserAvatar16,
  UserAvatar32,
  WarningAlt16,
} from '@carbon/icons-vue'
import { useRouter } from 'vue-router'

import { useSessionStore } from '@/stores/session'
import { useNoticeStore } from '@/stores/notice'
import { useModulesStore } from '@/stores/modules'
import { MODULES } from '@/lib/modules'
import { accountApi, accountRecordsApi, statusApi } from '@/lib/api'
import { StargateError, buildUrl } from '@/lib/api/client'
import type { AccountStatus, Profile } from '@/lib/api/types'
import { age, utcStamp } from '@/lib/format'
import { pickImage } from '@/lib/picker'
import AccountNav from '@/components/AccountNav.vue'
import { ConsolePanel, CopyButton, TextField } from '@solsynth/island-ui'

const { t } = useI18n()
const session = useSessionStore()
const notice = useNoticeStore()
const modules = useModulesStore()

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
const statusOpen = ref(false)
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
    statusOpen.value = false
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
    statusOpen.value = false
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    statusBusy.value = false
  }
}

function openStatus() {
  if (!currentStatus.value) {
    statusLabel.value = ''
    statusSymbol.value = ''
  }
  statusOpen.value = true
}

const profile = computed<Profile | undefined>(() => session.account?.profile)

const accountName = computed(() => session.account?.name ?? session.identity?.name ?? '')

/**
 * Profile art uses the reference's own URL when present and falls back to the
 * account's canonical `/accounts/:name/{picture|background}` redirect endpoint
 * (matching the shell header and public profile) instead of guessing the drive
 * origin or requesting a thumbnail derivative that may not exist.
 */
function profileArtSrc(
  ref: { id?: string | null; url?: string | null } | undefined | null,
  endpoint: 'picture' | 'background',
): string {
  if (!ref) return ''
  if (ref.url) return ref.url
  return accountName.value
    ? buildUrl(`/accounts/${encodeURIComponent(accountName.value)}/${endpoint}`)
    : ''
}

const pictureSrc = computed(() => profileArtSrc(profile.value?.picture, 'picture'))
const backgroundSrc = computed(() => profileArtSrc(profile.value?.background, 'background'))
const pictureFailed = ref(false)
const backgroundFailed = ref(false)

watch(pictureSrc, () => {
  pictureFailed.value = false
})
watch(backgroundSrc, () => {
  backgroundFailed.value = false
})

/** The effective score from the records service; the profile copy can be stale. */
const socialCredits = ref<number | null>(null)
const creditsValue = computed(() => {
  const value = socialCredits.value ?? profile.value?.social_credits
  return typeof value === 'number' ? value.toFixed(1) : '0'
})

const displayName = computed(() => {
  const value = profile.value
  if (!value) return session.account?.name ?? '—'
  const parts = [value.first_name, value.middle_name, value.last_name].filter(Boolean)
  return parts.length ? parts.join(' ') : (session.account?.name ?? '—')
})

/**
 * The profile fields, in the order the data sheet reads them. The hero's
 * completeness meter draws one tick per entry, so the number always explains
 * itself: six fields, the filled ticks are the ones the account still has.
 */
const completionFields = computed(() => {
  const value = profile.value
  return [
    { key: 'first_name', label: t('account.firstName'), done: Boolean(value?.first_name) },
    { key: 'last_name', label: t('account.lastName'), done: Boolean(value?.last_name) },
    { key: 'bio', label: t('account.bio'), done: Boolean(value?.bio) },
    { key: 'location', label: t('account.location'), done: Boolean(value?.location) },
    { key: 'pronouns', label: t('account.pronouns'), done: Boolean(value?.pronouns) },
    { key: 'birthday', label: t('account.birthday'), done: Boolean(value?.birthday) },
  ]
})

const completion = computed(() => {
  const fields = completionFields.value
  return Math.round((fields.filter((field) => field.done).length / fields.length) * 100)
})

/** Only the profile facts the account actually filled in, as hero chips. */
const metaChips = computed(() => {
  const value = profile.value
  if (!value) return []
  return [value.pronouns, value.location, value.time_zone].filter(
    (entry): entry is string => Boolean(entry),
  )
})

const memberSince = computed(() => utcStamp(session.account?.created_at).slice(0, 10))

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
  if (modules.hasAll([MODULES.accountRecords])) {
    accountRecordsApi
      .credits()
      .then((value) => {
        socialCredits.value = typeof value === 'number' ? value : null
      })
      .catch(() => {})
  }
})
</script>

<template>
  <div>
    <!--
      The identity hero is the page. It borrows the account's own cover and
      portrait, the way Solian's drawer does, and keeps the facts that make an
      account recognisable in one band: handle, name, status, standing.
    -->
    <section class="overflow-hidden rounded-sheet bg-base-200/60">
      <div class="relative h-32 overflow-hidden bg-tint sm:h-44">
        <img
          v-if="backgroundSrc && !backgroundFailed"
          :src="backgroundSrc"
          alt=""
          class="h-full w-full object-cover"
          @error="backgroundFailed = true"
        />
        <span
          v-else
          class="brand-watermark pointer-events-none absolute -right-8 -top-10 h-52 w-52 opacity-[0.07]"
          aria-hidden="true"
        />
        <div
          class="absolute inset-0 bg-gradient-to-t from-base-200/85 via-base-200/10 to-transparent"
        />
      </div>

      <div class="px-5 pb-5 sm:px-7 sm:pb-6">
        <div class="relative z-10 flex flex-wrap items-end gap-x-5 gap-y-3">
          <div
            class="-mt-11 size-22 shrink-0 overflow-hidden rounded-card bg-base-300 ring-4 ring-base-200 sm:-mt-12 sm:size-24"
          >
            <img
              v-if="pictureSrc && !pictureFailed"
              :src="pictureSrc"
              alt=""
              class="h-full w-full object-cover"
              @error="pictureFailed = true"
            />
            <span v-else class="grid h-full w-full place-items-center text-faint">
              <UserAvatar32 aria-hidden="true" />
            </span>
          </div>

          <div class="min-w-0 flex-1 pt-3">
            <p class="text-2xs text-faint">@{{ session.account?.name }}</p>
            <h1 class="title mt-0.5 text-xl text-base-content sm:text-2xl">{{ displayName }}</h1>
            <div v-if="metaChips.length" class="mt-2 flex flex-wrap gap-1.5">
              <span v-for="entry in metaChips" :key="entry" class="chip">{{ entry }}</span>
            </div>
          </div>

          <div v-if="!editing" class="pt-3">
            <button type="button" class="btn btn-primary btn-sm" @click="editing = true">
              {{ t('account.editProfile') }}
            </button>
          </div>
        </div>

        <div class="mt-4 flex flex-wrap items-center gap-1.5">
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
          <span class="chip">{{ t('account.level') }} {{ profile?.level ?? 0 }}</span>
          <span v-if="session.account?.is_superuser" class="chip chip-active">
            {{ t('account.platformAdmin') }}
          </span>
          <span class="chip">{{ t('account.memberSince') }} {{ memberSince }}</span>
        </div>

        <button
          type="button"
          class="mt-4 flex w-full items-center gap-3 rounded-card bg-raised px-4 py-3 text-left transition-colors hover:bg-raised-hover"
          :aria-label="t('account.liveStatus')"
          @click="openStatus"
        >
          <span
            class="grid size-8 shrink-0 place-items-center rounded-chip bg-base-300/60 text-sm"
            aria-hidden="true"
          >
            {{ statusSymbol || '◌' }}
          </span>
          <span class="min-w-0 flex-1">
            <span class="block text-2xs text-faint">{{ t('account.liveStatus') }}</span>
            <span
              class="block truncate text-xs"
              :class="statusLabel ? 'text-dim' : 'text-faint'"
            >
              {{ statusLabel || t('account.statusPlaceholder') }}
            </span>
          </span>
          <Edit16 class="shrink-0 text-faint" aria-hidden="true" />
        </button>
      </div>
    </section>

    <AccountNav class="mt-6" />

    <div class="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_320px]">
      <div class="space-y-6">
        <ConsolePanel
          :icon="User16"
          :title="t('account.profile')"
          :note="t('account.updated', { time: age(profile?.updated_at) })"
        >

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

            <div class="flex items-center gap-2 pt-1">
              <button type="submit" class="btn btn-primary btn-sm" :disabled="saving">
                {{ saving ? t('common.saving') : t('account.saveProfile') }}
              </button>
              <button type="button" class="btn btn-ghost btn-sm" :disabled="saving" @click="cancel">
                {{ t('common.cancel') }}
              </button>
            </div>
          </form>

          <div v-else>
            <p class="max-w-2xl whitespace-pre-line text-[13px] leading-relaxed text-dim">
              {{ profile?.bio || t('account.noBio') }}
            </p>
            <dl class="mt-5 grid gap-x-8 gap-y-3 sm:grid-cols-2">
              <div class="flex items-baseline justify-between gap-4 py-1">
                <dt class="text-2xs text-faint">{{ t('account.pronouns') }}</dt>
                <dd class="text-xs text-dim">{{ profile?.pronouns || '—' }}</dd>
              </div>
              <div class="flex items-baseline justify-between gap-4 py-1">
                <dt class="text-2xs text-faint">{{ t('account.location') }}</dt>
                <dd class="text-xs text-dim">{{ profile?.location || '—' }}</dd>
              </div>
              <div class="flex items-baseline justify-between gap-4 py-1">
                <dt class="text-2xs text-faint">{{ t('account.timeZone') }}</dt>
                <dd class="text-xs text-dim">{{ profile?.time_zone || '—' }}</dd>
              </div>
              <div class="flex items-baseline justify-between gap-4 py-1">
                <dt class="text-2xs text-faint">{{ t('account.birthday') }}</dt>
                <dd class="text-xs text-dim">
                  {{ profile?.birthday ? utcStamp(profile.birthday).slice(0, 10) : '—' }}
                </dd>
              </div>
            </dl>
          </div>
        </ConsolePanel>

        <!-- Profile art is a Drive reference: the picker chooses the file,
             the profile patch stores its id. -->
        <ConsolePanel :icon="Camera16" :title="t('account.art')" :description="t('account.artHint')">
          <div class="grid gap-4 sm:grid-cols-2">
            <div>
              <div class="h-28 overflow-hidden rounded-card bg-base-300">
                <img
                  v-if="pictureSrc && !pictureFailed"
                  :src="pictureSrc"
                  alt=""
                  class="h-full w-full object-cover"
                  @error="pictureFailed = true"
                />
                <span v-else class="grid h-full w-full place-items-center text-2xs text-faint">
                  {{ t('account.noPicture') }}
                </span>
              </div>
              <div class="mt-2 flex items-center justify-between gap-2">
                <p class="text-2xs text-faint">{{ t('account.picture') }}</p>
                <div class="flex items-center gap-1">
                  <button
                    type="button"
                    class="btn btn-ghost btn-xs"
                    :disabled="artBusy !== null"
                    @click="chooseArt('picture')"
                  >
                    {{ artBusy === 'picture' ? t('account.choosing') : t('common.edit') }}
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
            </div>

            <div>
              <div class="h-28 overflow-hidden rounded-card bg-base-300">
                <img
                  v-if="backgroundSrc && !backgroundFailed"
                  :src="backgroundSrc"
                  alt=""
                  class="h-full w-full object-cover"
                  @error="backgroundFailed = true"
                />
                <span v-else class="grid h-full w-full place-items-center text-2xs text-faint">
                  {{ t('account.noBackground') }}
                </span>
              </div>
              <div class="mt-2 flex items-center justify-between gap-2">
                <p class="text-2xs text-faint">{{ t('account.background') }}</p>
                <div class="flex items-center gap-1">
                  <button
                    type="button"
                    class="btn btn-ghost btn-xs"
                    :disabled="artBusy !== null"
                    @click="chooseArt('background')"
                  >
                    {{ artBusy === 'background' ? t('account.choosing') : t('common.edit') }}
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
          </div>
        </ConsolePanel>

        <ConsolePanel :icon="UserAvatar16" :title="t('account.identity')">
          <dl class="space-y-3">
            <div class="flex items-baseline justify-between gap-4">
              <dt class="text-2xs text-faint">{{ t('account.name') }}</dt>
              <dd class="font-mono text-xs text-dim">@{{ session.account?.name }}</dd>
            </div>
            <div class="flex items-baseline justify-between gap-4">
              <dt class="text-2xs text-faint">{{ t('account.displayName') }}</dt>
              <dd class="text-xs text-dim">{{ displayName }}</dd>
            </div>
            <div class="flex items-center justify-between gap-4">
              <dt class="shrink-0 text-2xs text-faint">{{ t('account.accountId') }}</dt>
              <dd class="flex min-w-0 items-center gap-1.5">
                <span class="truncate font-mono text-2xs text-dim">{{ session.account?.id }}</span>
                <CopyButton
                  :value="session.account?.id ?? ''"
                  :label="t('common.copy')"
                  :copied-label="t('common.copied')"
                />
              </dd>
            </div>
            <div class="flex items-baseline justify-between gap-4">
              <dt class="text-2xs text-faint">{{ t('account.locale') }}</dt>
              <dd class="text-xs text-dim">
                {{ session.account?.language }} / {{ session.account?.region }}
              </dd>
            </div>
            <div class="flex items-baseline justify-between gap-4">
              <dt class="text-2xs text-faint">{{ t('account.memberSince') }}</dt>
              <dd class="font-mono text-2xs text-dim">{{ memberSince }}</dd>
            </div>
          </dl>
        </ConsolePanel>
      </div>

      <div class="space-y-6">
        <ConsolePanel
          :icon="UserAvatar16"
          :title="t('account.completenessTitle')"
          :note="`${completion}%`"
        >
          <div class="flex gap-1" role="img" :aria-label="`${completion}%`">
            <span
              v-for="field in completionFields"
              :key="field.key"
              class="h-1.5 flex-1 rounded-full"
              :class="field.done ? 'bg-primary' : 'bg-base-300'"
              :title="field.label"
            />
          </div>
          <p class="mt-3 text-2xs leading-relaxed text-faint">
            {{ t('account.completenessHint') }}
          </p>
        </ConsolePanel>

        <ConsolePanel :icon="Star16" :title="t('account.standing')">
          <dl class="space-y-3">
            <div class="flex items-baseline justify-between text-xs">
              <dt class="text-faint">{{ t('account.level') }}</dt>
              <dd class="numeric text-dim">{{ profile?.level ?? 0 }}</dd>
            </div>
            <div class="flex items-baseline justify-between text-xs">
              <dt class="text-faint">{{ t('account.experience') }}</dt>
              <dd class="numeric text-dim">{{ profile?.experience ?? 0 }}</dd>
            </div>
            <div class="flex items-baseline justify-between text-xs">
              <dt class="text-faint">{{ t('account.socialCredits') }}</dt>
              <dd class="numeric text-dim">{{ creditsValue }}</dd>
            </div>
            <div class="flex items-baseline justify-between text-xs">
              <dt class="text-faint">{{ t('account.perkLevel') }}</dt>
              <dd class="numeric text-dim">{{ session.account?.perk_level ?? 0 }}</dd>
            </div>
          </dl>
        </ConsolePanel>

        <ConsolePanel :icon="Time16" :title="t('account.lastSeen')">
          <p class="text-xs text-dim">
            {{ t('account.lastSeenAgo', { time: age(profile?.last_seen_at) }) }}
          </p>
          <p v-if="profile?.last_seen_at" class="mt-1 font-mono text-2xs text-faint">
            {{ utcStamp(profile.last_seen_at) }}
          </p>
          <p class="mt-3 text-2xs leading-relaxed text-faint">
            {{ t('account.lastSeenHint') }}
          </p>
        </ConsolePanel>

        <ConsolePanel :icon="WarningAlt16" tone="danger" :title="t('account.dangerZone')">
          <p class="text-xs leading-relaxed text-dim">{{ t('account.dangerZoneHint') }}</p>
          <button type="button" class="btn btn-error btn-sm mt-4 w-full" @click="openDelete">
            {{ t('account.deleteAccount') }}
          </button>
        </ConsolePanel>
      </div>
    </div>

    <dialog
      v-if="statusOpen"
      class="modal modal-open"
      aria-modal="true"
      aria-labelledby="status-title"
    >
      <div class="modal-box max-w-md overflow-hidden p-0">
        <div class="bg-base-200/40 px-6 py-5">
          <h2 id="status-title" class="text-sm font-semibold text-base-content">
            {{ t('account.liveStatus') }}
          </h2>
        </div>
        <form class="px-6 py-5" @submit.prevent="saveStatus">
          <div class="flex items-end gap-3">
            <TextField
              id="status-symbol"
              v-model="statusSymbol"
              root-class="w-20"
              :label="t('account.statusSymbol')"
              placeholder="✨"
            />
            <TextField
              id="status-label"
              v-model="statusLabel"
              root-class="min-w-0 flex-1"
              :label="t('account.statusLabel')"
              :placeholder="t('account.statusPlaceholder')"
            />
          </div>
          <div class="mt-5 flex items-center justify-between gap-2">
            <button
              v-if="currentStatus"
              type="button"
              class="btn btn-ghost btn-sm text-error"
              :disabled="statusBusy"
              @click="clearStatus"
            >
              {{ t('common.clear') }}
            </button>
            <span v-else />
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="btn btn-ghost btn-sm"
                :disabled="statusBusy"
                @click="statusOpen = false"
              >
                {{ t('common.cancel') }}
              </button>
              <button type="submit" class="btn btn-primary btn-sm" :disabled="statusBusy">
                {{ statusBusy ? t('common.saving') : t('common.save') }}
              </button>
            </div>
          </div>
        </form>
      </div>
      <button
        type="button"
        class="modal-backdrop bg-black/60"
        :aria-label="t('common.close')"
        @click="statusOpen = false"
      />
    </dialog>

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
