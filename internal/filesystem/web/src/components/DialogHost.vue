<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Close16, View16, WarningAlt16 } from '@carbon/icons-vue'

import CopyButton from './CopyButton.vue'
import FolderPicker from './FolderPicker.vue'
import IconButton from './IconButton.vue'
import TextField from './TextField.vue'
import { PERM_DELETE, PERM_MANAGE, PERM_READ, PERM_SHARE, PERM_WRITE } from '@/lib/api/types'
import type { ACLEffect, ACLEntryInput, ACLSubjectType, FileACLDetail } from '@/lib/api/types'
import {
  formatBytes,
  formatCount,
  formatDateTime,
  kindLabel,
  mimeOf,
  shortHash,
} from '@/lib/format'
import { useFileOpener } from '@/lib/opening'
import { useSessionStore } from '@/stores/session'
import { useUiStore } from '@/stores/ui'
import { useVaultStore } from '@/stores/vault'

const ui = useUiStore()
const vault = useVaultStore()
const session = useSessionStore()
const opener = useFileOpener()
const { t } = useI18n()

const dialog = computed(() => ui.dialog)

const folderName = ref('')
const renameName = ref('')
const destination = ref<string | null>(null)
const folderField = ref<InstanceType<typeof TextField> | null>(null)
const renameField = ref<InstanceType<typeof TextField> | null>(null)

const moveFiles = computed(() => (dialog.value?.kind === 'move' ? dialog.value.files : []))
const renameFile = computed(() => (dialog.value?.kind === 'rename' ? dialog.value.file : null))
const confirmFiles = computed(() =>
  dialog.value?.kind === 'recycle' || dialog.value?.kind === 'purge' ? dialog.value.files : [],
)

const inspectFile = computed(() => (dialog.value?.kind === 'inspect' ? dialog.value.file : null))
const permissionFile = computed(() =>
  dialog.value?.kind === 'permissions' ? dialog.value.file : null,
)

const permissionDetail = ref<FileACLDetail | null>(null)
const permissionDraft = ref<ACLEntryInput[]>([])
const inheritDraft = ref(true)
const permissionLoading = ref(false)
const permissionError = ref('')
const newSubjectType = ref<ACLSubjectType>('account')
const newSubjectId = ref('')
const newEffect = ref<ACLEffect>('allow')
const newRole = ref<'viewer' | 'editor' | 'contributor' | 'manager'>('viewer')
const grantError = ref('')
let permissionSeq = 0

const publicAccess = computed(
  () => permissionDraft.value.find((entry) => entry.subject_type === 'public')?.effect === 'allow',
)
const grants = computed(() =>
  permissionDraft.value.filter((entry) => entry.subject_type !== 'public'),
)
const inheritedEntries = computed(() => permissionDetail.value?.inherited ?? [])
const subjectNeedsId = computed(
  () => newSubjectType.value !== 'public' && newSubjectType.value !== 'authenticated',
)

const inspectAccess = computed(() =>
  inspectFile.value?.permission_status?.visibility === 'public'
    ? t('preview.public')
    : t('preview.private'),
)
const inspectOwner = computed(() => {
  const owner = inspectFile.value?.account_id
  if (!owner) return ''
  return owner === session.identity?.id ? t('dialog.permissionsYou') : owner
})

/** The facts sheet is one full-width record: label, value, and copy action. */
const inspectFacts = computed(() => {
  const file = inspectFile.value
  if (!file) return []
  const facts: Array<{
    key: string
    label: string
    value: string
    mono?: boolean
    copy?: boolean
  }> = [
    { key: 'name', label: t('dialog.nameLabel'), value: file.name },
    { key: 'id', label: t('dialog.inspectId'), value: file.id, mono: true, copy: true },
    { key: 'kind', label: t('meta.kind'), value: kindLabel(file) },
    { key: 'type', label: t('meta.type'), value: mimeOf(file), mono: true },
    { key: 'size', label: t('meta.size'), value: formatBytes(file.object?.size) },
    {
      key: 'indexed',
      label: t('meta.indexed'),
      value: file.indexed ? t('meta.yes') : t('meta.no'),
    },
    { key: 'access', label: t('dialog.inspectAccess'), value: inspectAccess.value },
    { key: 'owner', label: t('dialog.inspectOwner'), value: inspectOwner.value, mono: true },
    { key: 'parent', label: t('dialog.inspectParent'), value: file.parent_id ?? '—', mono: true },
  ]
  if (file.object_id) {
    facts.push({
      key: 'object',
      label: t('meta.objectId'),
      value: file.object_id,
      mono: true,
      copy: true,
    })
  }
  const storageKey = file.storage_key ?? file.object?.storage_key
  if (storageKey) {
    facts.push({
      key: 'storage',
      label: t('dialog.inspectStorageKey'),
      value: storageKey,
      mono: true,
    })
  }
  if (file.object?.hash) {
    facts.push({
      key: 'hash',
      label: t('meta.hash'),
      value: shortHash(file.object.hash),
      mono: true,
    })
  }
  if (file.description) {
    facts.push({ key: 'description', label: t('dialog.descriptionLabel'), value: file.description })
  }
  facts.push(
    { key: 'created', label: t('meta.created'), value: formatDateTime(file.created_at) },
    { key: 'modified', label: t('meta.modified'), value: formatDateTime(file.updated_at) },
  )
  return facts
})

const busy = computed(() => vault.actionBusy !== null)
const totalBytes = computed(() =>
  confirmFiles.value.reduce((sum, file) => sum + (file.object?.size ?? 0), 0),
)
const selectionLabel = computed(() => {
  const files = moveFiles.value
  if (files.length === 1) return files[0]?.name ?? t('dialog.object')
  return t('drive.manyItems', { n: formatCount(files.length) })
})
const confirmLabel = computed(() => {
  const files = confirmFiles.value
  if (files.length === 1) return files[0]?.name ?? t('dialog.object')
  return t('drive.manyItems', { n: formatCount(files.length) })
})
const confirmNoun = computed(() => {
  const files = confirmFiles.value
  const count = files.length
  const key = files.every((file) => file.is_folder) ? 'dialog.nounFolder' : 'dialog.nounObject'
  return t(key, { n: formatCount(count) }, count)
})
const sizeClause = computed(() =>
  totalBytes.value > 0 ? t('dialog.sizeClause', { size: formatBytes(totalBytes.value) }) : '',
)

/** Every sheet keeps the full body measure; wide kinds earn more columns. */
const dialogWidth = computed(() => {
  switch (dialog.value?.kind) {
    case 'permissions':
      return 'sm:max-w-[720px]'
    case 'inspect':
      return 'sm:max-w-[580px]'
    case 'move':
      return 'sm:max-w-[540px]'
    case 'shortcuts':
      return 'sm:max-w-[520px]'
    default:
      return 'sm:max-w-[480px]'
  }
})

const dialogHeading = computed(() => {
  switch (dialog.value?.kind) {
    case 'new-folder':
      return t('dialog.newFolder')
    case 'rename':
      return t('dialog.rename')
    case 'move':
      return t('dialog.moveTitle', { selection: selectionLabel.value })
    case 'recycle':
      return t('dialog.recycleTitle', { selection: confirmLabel.value })
    case 'purge':
      return t('dialog.purgeTitle', { selection: confirmLabel.value })
    case 'inspect':
      return inspectFile.value?.name ?? t('dialog.inspectNote')
    case 'permissions':
      return t('dialog.permissionsTitle')
    case 'shortcuts':
      return t('shortcuts.title')
    default:
      return ''
  }
})

const dialogNote = computed(() => {
  switch (dialog.value?.kind) {
    case 'new-folder':
      return t('dialog.newFolderNote')
    case 'rename':
      return t('dialog.renameNote')
    case 'move':
      return t('dialog.moveNote')
    case 'recycle':
      return t('dialog.recycleBody', {
        noun: confirmNoun.value,
        size: sizeClause.value,
      })
    case 'purge':
      return t('dialog.purgeBody', { noun: confirmNoun.value, size: sizeClause.value })
    case 'inspect':
      return t('dialog.inspectNote')
    case 'permissions':
      return publicAccess.value
        ? t('dialog.permissionsNotePublic', { name: permissionFile.value?.name ?? '' })
        : t('dialog.permissionsNote', { name: permissionFile.value?.name ?? '' })
    case 'shortcuts':
      return t('shortcuts.note')
    default:
      return ''
  }
})

const shortcutRows = computed<[string, string][]>(() => [
  [t('shortcuts.palette'), '⌘ K'],
  [t('shortcuts.dismiss'), 'Esc'],
  [t('shortcuts.newFolder'), 'N'],
  [t('shortcuts.upload'), 'U'],
  [t('shortcuts.recycle'), 'Del'],
  [t('shortcuts.open'), '↵'],
  [t('shortcuts.rangeSelect'), 'Shift click'],
  [t('shortcuts.toggleSelect'), '⌘ click'],
  [t('shortcuts.moveCursor'), '↑ ↓'],
])

watch(
  dialog,
  async (value) => {
    if (!value) {
      permissionSeq += 1
      return
    }
    await nextTick()
    if (value.kind === 'new-folder') {
      folderName.value = ''
      folderField.value?.focus()
    } else if (value.kind === 'rename') {
      renameName.value = value.file.name
      renameField.value?.focus()
      if (renameField.value?.el instanceof HTMLInputElement) renameField.value.el.select()
    } else if (value.kind === 'move') {
      destination.value = vault.folderId
    } else if (value.kind === 'permissions') {
      const seq = ++permissionSeq
      permissionDetail.value = null
      permissionDraft.value = []
      permissionError.value = ''
      permissionLoading.value = true
      newSubjectType.value = 'account'
      newSubjectId.value = ''
      newEffect.value = 'allow'
      newRole.value = 'viewer'
      grantError.value = ''
      try {
        const detail = await vault.aclFor(value.file)
        if (seq !== permissionSeq) return
        permissionDetail.value = detail
        inheritDraft.value = detail.inherit_acl
        permissionDraft.value = detail.direct.map((entry) => ({
          subject_type: entry.subject_type,
          subject_id: entry.subject_id,
          effect: entry.effect,
          permissions: entry.permissions,
          inheritable: entry.inheritable,
          expires_at: entry.expires_at ?? null,
        }))
      } catch (caught) {
        if (seq !== permissionSeq) return
        permissionError.value =
          caught instanceof Error ? caught.message : t('dialog.permissionsLoadFailed')
      } finally {
        if (seq === permissionSeq) permissionLoading.value = false
      }
    }
  },
  { immediate: true },
)

function close() {
  if (busy.value) return
  ui.closeDialog()
}

function onDestination(payload: { id: string | null; path: string }) {
  destination.value = payload.id
}

async function submitFolder() {
  const name = folderName.value.trim()
  if (!name || busy.value) return
  try {
    await vault.createFolder(name)
    ui.closeDialog()
  } catch {
    // The store reports the failure and keeps the dialog open.
  }
}

async function submitRename() {
  const file = renameFile.value
  const name = renameName.value.trim()
  if (!file || !name || busy.value) return
  try {
    await vault.rename(file, name)
    ui.closeDialog()
  } catch {
    // Keep the dialog open.
  }
}

async function submitMove() {
  if (moveFiles.value.length === 0 || busy.value) return
  try {
    await vault.move(moveFiles.value, destination.value)
    ui.closeDialog()
  } catch {
    // Keep the dialog open.
  }
}

async function submitRecycle() {
  if (confirmFiles.value.length === 0 || busy.value) return
  try {
    await vault.recycle(confirmFiles.value)
    ui.closeDialog()
  } catch {
    // Keep the dialog open.
  }
}

async function submitPurge() {
  if (confirmFiles.value.length === 0 || busy.value) return
  try {
    await vault.purge(confirmFiles.value)
    ui.closeDialog()
  } catch {
    // Keep the dialog open.
  }
}

/** Flips the anonymous read grant in the staged set; nothing is sent until Save. */
function togglePublicAccess() {
  if (!permissionFile.value || busy.value) return
  const rest = permissionDraft.value.filter((entry) => entry.subject_type !== 'public')
  permissionDraft.value = [
    ...rest,
    {
      subject_type: 'public',
      subject_id: '',
      effect: publicAccess.value ? 'deny' : 'allow',
      permissions: PERM_READ,
      inheritable: true,
    },
  ]
}

function toggleInheritance() {
  if (busy.value) return
  inheritDraft.value = !inheritDraft.value
}

function removeGrant(index: number) {
  const next = [...permissionDraft.value]
  next.splice(index, 1)
  permissionDraft.value = next
}

function addGrant() {
  const id = newSubjectId.value.trim()
  if (subjectNeedsId.value && !id) {
    grantError.value = t('dialog.permissionsInvalid')
    return
  }
  const duplicate = grants.value.some(
    (entry) =>
      entry.subject_type === newSubjectType.value &&
      entry.subject_id === id &&
      entry.effect === newEffect.value,
  )
  if (duplicate) {
    grantError.value = t('dialog.permissionsDuplicate')
    return
  }
  permissionDraft.value = [
    ...permissionDraft.value,
    {
      subject_type: newSubjectType.value,
      subject_id: id,
      effect: newEffect.value,
      role: newRole.value,
      inheritable: true,
    },
  ]
  newSubjectId.value = ''
  grantError.value = ''
}

const ROLE_MASKS: Array<['viewer' | 'editor' | 'contributor' | 'manager', number]> = [
  ['viewer', PERM_READ],
  ['editor', PERM_READ | PERM_WRITE],
  ['contributor', PERM_READ | PERM_WRITE | PERM_DELETE],
  ['manager', PERM_READ | PERM_WRITE | PERM_DELETE | PERM_SHARE | PERM_MANAGE],
]

function roleText(mask: number): string {
  const preset = ROLE_MASKS.find(([, value]) => value === mask)
  return preset ? t(`dialog.permissions_${preset[0]}`) : t('dialog.permissions_custom')
}

async function submitPermissions() {
  const file = permissionFile.value
  if (!file || busy.value || permissionLoading.value || permissionError.value) return
  try {
    await vault.saveACL(file, {
      inherit_acl: inheritDraft.value,
      entries: permissionDraft.value,
    })
    ui.closeDialog()
  } catch {
    // The store reports the failure and the dialog keeps the draft.
  }
}

function inspectPermissions() {
  if (!inspectFile.value) return
  ui.openDialog({ kind: 'permissions', file: inspectFile.value })
}

function openInspected() {
  if (!inspectFile.value) return
  const file = inspectFile.value
  ui.closeDialog()
  opener.open(file)
}
</script>

<template>
  <Teleport to="body">
    <Transition
      enter-active-class="transition duration-150 ease-out"
      enter-from-class="opacity-0"
      leave-active-class="transition duration-100 ease-in"
      leave-to-class="opacity-0"
    >
      <div
        v-if="dialog"
        class="palette-backdrop fixed inset-0 z-[75] flex items-end justify-center overflow-y-auto bg-base-100/66 p-0 backdrop-blur-md sm:items-center sm:p-6"
        @mousedown.self="close"
      >
        <div
          class="palette-in relative flex max-h-[92dvh] w-full flex-col overflow-hidden rounded-t-[28px] bg-base-200 shadow-[0_50px_120px_-60px_rgb(0_0_0/0.95)] sm:max-h-[min(88dvh,880px)] sm:rounded-[28px]"
          :class="dialogWidth"
          role="dialog"
          aria-modal="true"
          aria-labelledby="dialog-title"
        >
          <header class="flex shrink-0 items-start gap-3 bg-base-100/22 px-5 py-4 sm:px-6 sm:py-5">
            <div class="min-w-0 flex-1">
              <h2
                id="dialog-title"
                class="display-title break-words text-[18px] leading-snug"
                :class="dialog.kind === 'purge' ? 'text-error' : 'text-base-content'"
              >
                {{ dialogHeading }}
              </h2>
              <p
                v-if="dialogNote"
                class="mt-1.5 max-w-[62ch] text-[12.5px] leading-relaxed text-faint"
              >
                {{ dialogNote }}
              </p>
            </div>
            <IconButton :label="t('dialog.close')" @click="close">
              <Close16 />
            </IconButton>
          </header>

          <form
            v-if="dialog.kind === 'new-folder'"
            class="flex min-h-0 flex-1 flex-col"
            @submit.prevent="submitFolder"
          >
            <div class="min-h-0 flex-1 overflow-y-auto px-5 py-5 sm:px-6">
              <TextField
                ref="folderField"
                v-model="folderName"
                :label="t('dialog.folderName')"
                :placeholder="t('dialog.folderPlaceholder')"
                autocomplete="off"
                maxlength="160"
              />
            </div>
            <footer class="flex shrink-0 justify-end gap-2 bg-base-100/22 px-5 py-4 sm:px-6">
              <button class="btn btn-ghost btn-sm" type="button" @click="close">
                {{ t('dialog.cancel') }}
              </button>
              <button
                class="btn btn-primary btn-sm"
                type="submit"
                :disabled="!folderName.trim() || busy"
              >
                {{ busy ? t('dialog.creating') : t('dialog.create') }}
              </button>
            </footer>
          </form>

          <form
            v-else-if="dialog.kind === 'rename'"
            class="flex min-h-0 flex-1 flex-col"
            @submit.prevent="submitRename"
          >
            <div class="min-h-0 flex-1 overflow-y-auto px-5 py-5 sm:px-6">
              <TextField
                ref="renameField"
                v-model="renameName"
                :label="t('dialog.nameLabel')"
                autocomplete="off"
                maxlength="255"
              />
            </div>
            <footer class="flex shrink-0 justify-end gap-2 bg-base-100/22 px-5 py-4 sm:px-6">
              <button class="btn btn-ghost btn-sm" type="button" @click="close">
                {{ t('dialog.cancel') }}
              </button>
              <button
                class="btn btn-primary btn-sm"
                type="submit"
                :disabled="!renameName.trim() || renameName.trim() === renameFile?.name || busy"
              >
                {{ busy ? t('dialog.renaming') : t('dialog.renameAction') }}
              </button>
            </footer>
          </form>

          <template v-else-if="dialog.kind === 'move'">
            <div class="min-h-0 flex-1 overflow-y-auto px-5 py-5 sm:px-6">
              <FolderPicker
                :initial-id="vault.folderId"
                :exclude="moveFiles.map((file) => file.id)"
                @change="onDestination"
              />
            </div>
            <footer class="flex shrink-0 justify-end gap-2 bg-base-100/22 px-5 py-4 sm:px-6">
              <button class="btn btn-ghost btn-sm" type="button" @click="close">
                {{ t('dialog.cancel') }}
              </button>
              <button
                class="btn btn-primary btn-sm"
                type="button"
                :disabled="busy"
                @click="submitMove"
              >
                {{ busy ? t('dialog.moving') : t('dialog.moveHere') }}
              </button>
            </footer>
          </template>

          <template v-else-if="dialog.kind === 'recycle'">
            <div class="min-h-0 flex-1 overflow-y-auto px-5 py-5 sm:px-6">
              <div class="row-tile items-start gap-2.5">
                <div class="min-w-0">
                  <div class="text-[12px] font-semibold text-base-content">
                    {{ t('dialog.recoveryLabel') }}
                  </div>
                  <div class="mt-0.5 text-[11.5px] leading-relaxed text-faint">
                    {{ t('dialog.recoveryNote') }}
                  </div>
                </div>
              </div>
            </div>
            <footer class="flex shrink-0 justify-end gap-2 bg-base-100/22 px-5 py-4 sm:px-6">
              <button class="btn btn-ghost btn-sm" type="button" @click="close">
                {{ t('dialog.cancel') }}
              </button>
              <button
                class="btn btn-primary btn-sm"
                type="button"
                :disabled="busy"
                @click="submitRecycle"
              >
                {{ busy ? t('dialog.recycling') : t('dialog.moveToRecycle') }}
              </button>
            </footer>
          </template>

          <template v-else-if="dialog.kind === 'purge'">
            <div class="min-h-0 flex-1 overflow-y-auto px-5 py-5 sm:px-6">
              <div
                class="flex items-start gap-2.5 rounded-chip bg-error/12 px-3.5 py-3 text-[11.5px] leading-relaxed text-error"
              >
                <WarningAlt16 class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                {{ t('dialog.purgeWarning') }}
              </div>
            </div>
            <footer class="flex shrink-0 justify-end gap-2 bg-base-100/22 px-5 py-4 sm:px-6">
              <button class="btn btn-ghost btn-sm" type="button" @click="close">
                {{ t('dialog.cancel') }}
              </button>
              <button
                class="btn btn-error btn-sm"
                type="button"
                :disabled="busy"
                @click="submitPurge"
              >
                {{ busy ? t('dialog.purging') : t('preview.deleteForever') }}
              </button>
            </footer>
          </template>

          <template v-else-if="dialog.kind === 'inspect'">
            <div class="min-h-0 flex-1 overflow-y-auto px-5 py-5 sm:px-6">
              <dl class="flex flex-col gap-0.5">
                <div
                  v-for="fact in inspectFacts"
                  :key="fact.key"
                  class="flex items-start justify-between gap-6 rounded-chip bg-base-300/30 px-3 py-2 text-[12px]"
                >
                  <dt class="shrink-0 text-faint">{{ fact.label }}</dt>
                  <dd
                    class="flex min-w-0 items-center justify-end gap-1.5 text-right text-dim"
                    :class="fact.mono ? 'font-mono text-[11px]' : 'break-words'"
                  >
                    <span class="min-w-0" :class="fact.mono ? 'break-all' : 'break-words'">
                      {{ fact.value }}
                    </span>
                    <CopyButton v-if="fact.copy" :value="fact.value" label="id" compact />
                  </dd>
                </div>
              </dl>
            </div>
            <footer
              class="flex shrink-0 flex-wrap justify-end gap-2 bg-base-100/22 px-5 py-4 sm:px-6"
            >
              <button class="btn btn-ghost btn-sm" type="button" @click="inspectPermissions">
                {{ t('menu.permissions') }}
              </button>
              <button class="btn btn-outline btn-sm" type="button" @click="openInspected">
                <View16 />
                {{ t('dialog.inspectOpen') }}
              </button>
              <button class="btn btn-primary btn-sm" type="button" @click="close">
                {{ t('dialog.close') }}
              </button>
            </footer>
          </template>

          <template v-else-if="dialog.kind === 'permissions'">
            <div class="min-h-0 flex-1 overflow-y-auto px-5 py-5 sm:px-6">
              <div v-if="permissionLoading" class="flex flex-col gap-1">
                <div
                  v-for="row in 3"
                  :key="row"
                  class="h-11 rounded-chip bg-base-300/40 pulse-soft"
                />
              </div>

              <div v-else-if="permissionError" class="rounded-card bg-error/12 px-3.5 py-3">
                <p class="flex items-start gap-2 text-[11.5px] text-error">
                  <WarningAlt16 class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                  {{ permissionError }}
                </p>
                <p class="mt-1.5 text-[11px] leading-relaxed text-error/80">
                  {{ t('dialog.permissionsLoadHint') }}
                </p>
              </div>

              <template v-else>
                <div class="row-tile justify-between">
                  <div class="min-w-0">
                    <div class="text-[12.5px] text-base-content">
                      {{ t('dialog.permissionsInherit') }}
                    </div>
                    <div
                      class="mt-0.5 text-[11px] leading-relaxed"
                      :class="inheritDraft ? 'text-primary' : 'text-faint'"
                    >
                      {{
                        inheritDraft
                          ? t('dialog.permissionsInheritOn')
                          : t('dialog.permissionsInheritOff')
                      }}
                    </div>
                  </div>
                  <button
                    type="button"
                    role="switch"
                    :aria-checked="inheritDraft"
                    class="relative h-6 w-11 shrink-0 rounded-full transition-colors duration-150 disabled:opacity-50"
                    :class="inheritDraft ? 'bg-primary' : 'bg-base-300'"
                    :disabled="busy"
                    @click="toggleInheritance"
                  >
                    <span
                      class="absolute top-[3px] size-[18px] rounded-full transition-[left] duration-150"
                      :class="
                        inheritDraft ? 'left-[23px] bg-primary-content' : 'left-[3px] bg-faint'
                      "
                    />
                  </button>
                </div>

                <div class="row-tile mt-2 justify-between">
                  <div class="min-w-0">
                    <div class="text-[12.5px] text-base-content">
                      {{ t('dialog.permissionsPublic') }}
                    </div>
                    <div
                      class="mt-0.5 text-[11px] leading-relaxed"
                      :class="publicAccess ? 'text-primary' : 'text-faint'"
                    >
                      {{
                        publicAccess
                          ? t('dialog.permissionsPublicOn')
                          : t('dialog.permissionsPublicOff')
                      }}
                    </div>
                  </div>
                  <button
                    type="button"
                    role="switch"
                    :aria-checked="publicAccess"
                    class="relative h-6 w-11 shrink-0 rounded-full transition-colors duration-150 disabled:opacity-50"
                    :class="publicAccess ? 'bg-primary' : 'bg-base-300'"
                    :disabled="busy"
                    @click="togglePublicAccess"
                  >
                    <span
                      class="absolute top-[3px] size-[18px] rounded-full transition-[left] duration-150"
                      :class="
                        publicAccess ? 'left-[23px] bg-primary-content' : 'left-[3px] bg-faint'
                      "
                    />
                  </button>
                </div>

                <div class="mt-4 flex items-baseline justify-between gap-2 px-1">
                  <span class="text-[12px] font-semibold text-base-content">
                    {{ t('dialog.permissionsGrants') }}
                  </span>
                  <span v-if="grants.length" class="text-[10.5px] tabular-nums text-faint">
                    {{ formatCount(grants.length) }}
                  </span>
                </div>
                <ul v-if="grants.length" class="mt-1 flex flex-col gap-0.5">
                  <li
                    v-for="(entry, index) in grants"
                    :key="`${entry.subject_type}:${entry.subject_id}:${entry.effect}:${index}`"
                    class="flex items-center gap-2 rounded-chip bg-base-300/30 px-2.5 py-1.5 text-[11px]"
                  >
                    <span class="chip shrink-0">{{
                      t(`dialog.permissionsSubject_${entry.subject_type}`)
                    }}</span>
                    <code class="min-w-0 flex-1 truncate font-mono text-[10.5px] text-dim">
                      {{ entry.subject_id || '—' }}
                    </code>
                    <span
                      class="chip shrink-0"
                      :class="entry.effect === 'deny' ? 'text-error' : ''"
                    >
                      {{
                        entry.effect === 'deny'
                          ? t('dialog.permissionsDeny')
                          : roleText(entry.permissions ?? 0)
                      }}
                    </span>
                    <button
                      type="button"
                      class="shrink-0 rounded-chip p-1 text-faint transition-colors hover:bg-base-200 hover:text-error"
                      :aria-label="t('dialog.permissionsRemove')"
                      :title="t('dialog.permissionsRemove')"
                      :disabled="busy"
                      @click="removeGrant(index)"
                    >
                      <Close16 class="h-3 w-3" />
                    </button>
                  </li>
                </ul>
                <p
                  v-else
                  class="mt-1 rounded-chip bg-base-300/20 px-2.5 py-2 text-[11px] text-faint"
                >
                  {{ t('dialog.permissionsNoGrants') }}
                </p>

                <div v-if="inheritedEntries.length" class="mt-4">
                  <div class="flex items-baseline justify-between gap-2 px-1">
                    <span class="text-[12px] font-semibold text-base-content">
                      {{ t('dialog.permissionsInherited') }}
                    </span>
                    <span class="text-[10.5px] tabular-nums text-faint">
                      {{ formatCount(inheritedEntries.length) }}
                    </span>
                  </div>
                  <ul class="mt-1 flex flex-col gap-0.5">
                    <li
                      v-for="entry in inheritedEntries"
                      :key="entry.id"
                      class="flex items-center gap-2 rounded-chip bg-base-300/20 px-2.5 py-1.5 text-[11px]"
                    >
                      <span class="chip shrink-0">{{
                        t(`dialog.permissionsSubject_${entry.subject_type}`)
                      }}</span>
                      <code class="min-w-0 flex-1 truncate font-mono text-[10.5px] text-dim">{{
                        entry.subject_id || '—'
                      }}</code>
                      <span class="chip shrink-0">{{
                        entry.effect === 'deny'
                          ? t('dialog.permissionsDeny')
                          : roleText(entry.permissions)
                      }}</span>
                      <span class="min-w-0 flex-1 truncate text-right text-[10px] text-faint">
                        {{ t('dialog.permissionsInheritedFrom', { name: entry.source_file_name }) }}
                      </span>
                    </li>
                  </ul>
                </div>

                <div class="mt-4 rounded-card bg-base-300/25 p-2.5">
                  <div class="grid gap-1.5 sm:grid-cols-2">
                    <TextField
                      v-model="newSubjectType"
                      as="select"
                      :label="t('dialog.permissionsSubject')"
                      :disabled="busy"
                    >
                      <option value="account">{{ t('dialog.permissionsSubject_account') }}</option>
                      <option value="workspace">
                        {{ t('dialog.permissionsSubject_workspace') }}
                      </option>
                      <option value="workspace_role">
                        {{ t('dialog.permissionsSubject_workspace_role') }}
                      </option>
                      <option value="workspace_group">
                        {{ t('dialog.permissionsSubject_workspace_group') }}
                      </option>
                      <option value="authenticated">
                        {{ t('dialog.permissionsSubject_authenticated') }}
                      </option>
                    </TextField>
                    <TextField
                      v-if="subjectNeedsId"
                      v-model="newSubjectId"
                      :label="t('dialog.permissionsSubjectId')"
                      control-class="font-mono text-[11px]"
                      autocomplete="off"
                      :disabled="busy"
                    />
                  </div>

                  <div class="mt-2 flex flex-wrap items-center gap-2">
                    <span class="text-[11px] text-faint">{{ t('dialog.permissionsEffect') }}</span>
                    <div class="seg" role="group" :aria-label="t('dialog.permissionsEffect')">
                      <button
                        type="button"
                        class="seg-item"
                        :aria-selected="newEffect === 'allow'"
                        :disabled="busy"
                        @click="newEffect = 'allow'"
                      >
                        {{ t('dialog.permissionsAllow') }}
                      </button>
                      <button
                        type="button"
                        class="seg-item"
                        :aria-selected="newEffect === 'deny'"
                        :disabled="busy"
                        @click="newEffect = 'deny'"
                      >
                        {{ t('dialog.permissionsDeny') }}
                      </button>
                    </div>
                    <span class="text-[11px] text-faint">{{ t('dialog.permissionsLevel') }}</span>
                    <div class="seg" role="group" :aria-label="t('dialog.permissionsLevel')">
                      <button
                        v-for="option in ROLE_MASKS"
                        :key="option[0]"
                        type="button"
                        class="seg-item"
                        :aria-selected="newRole === option[0]"
                        :disabled="busy"
                        @click="newRole = option[0]"
                      >
                        {{ t(`dialog.permissions_${option[0]}`) }}
                      </button>
                    </div>
                  </div>

                  <button
                    class="btn btn-outline btn-sm mt-2 w-full"
                    type="button"
                    :disabled="busy"
                    @click="addGrant"
                  >
                    {{ t('dialog.permissionsAdd') }}
                  </button>
                  <p v-if="grantError" class="mt-1.5 text-[11px] text-error">{{ grantError }}</p>
                </div>
              </template>
            </div>
            <footer class="flex shrink-0 justify-end gap-2 bg-base-100/22 px-5 py-4 sm:px-6">
              <button class="btn btn-ghost btn-sm" type="button" @click="close">
                {{ t('dialog.cancel') }}
              </button>
              <button
                class="btn btn-primary btn-sm"
                type="button"
                :disabled="permissionLoading || Boolean(permissionError) || busy"
                @click="submitPermissions"
              >
                {{ busy ? t('dialog.permissionsSaving') : t('dialog.permissionsSave') }}
              </button>
            </footer>
          </template>

          <template v-else>
            <div class="min-h-0 flex-1 overflow-y-auto px-5 py-5 sm:px-6">
              <dl class="flex flex-col gap-0.5">
                <div
                  v-for="row in shortcutRows"
                  :key="row[0]"
                  class="flex items-center justify-between gap-4 rounded-chip bg-base-300/30 px-3 py-2 text-[11.5px]"
                >
                  <dt class="text-dim">{{ row[0] }}</dt>
                  <dd class="flex shrink-0 gap-1">
                    <span v-for="key in row[1].split(' ')" :key="key" class="kbd">{{ key }}</span>
                  </dd>
                </div>
              </dl>
            </div>
            <footer class="flex shrink-0 justify-end bg-base-100/22 px-5 py-4 sm:px-6">
              <button class="btn btn-primary btn-sm" type="button" @click="close">
                {{ t('dialog.close') }}
              </button>
            </footer>
          </template>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
