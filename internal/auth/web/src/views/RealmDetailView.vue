<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { Group16, Locked16, Search16, Settings16, TrashCan16 } from '@carbon/icons-vue'

import { realmApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type {
  AdminRealm,
  RealmGroup,
  RealmGroupMember,
  RealmMember,
} from '@/lib/api/types'
import { relative } from '@/lib/format'
import { resolveFileUrl } from '@/lib/media'
import { useNoticeStore } from '@/stores/notice'
import {
  AppMark,
  ConfirmAction,
  ConsolePanel,
  EmptyState,
  LoadingSkeleton,
  TabBox,
  TextField,
  UserAvatar,
  type ConsoleTab,
} from '@solsynth/island-ui'
import { accountAvatar } from '@/lib/avatar'

// The role tiers the server resolves (realm.RoleNormal/Moderator/Owner) and
// the grant keys `realm.KnownPermissionKeys` accepts, in display order.
const ROLE_LEVELS = [0, 50, 100] as const
const PERMISSION_KEYS = [
  'chat.send',
  'post.create',
  'post.comment',
  'media.upload',
  'post.moderate',
  'chat.moderate',
  'members.invite',
  'members.remove',
  'members.role',
  'members.label',
  'members.manage',
  'realm.manage',
] as const
const PERMISSION_LABELS: Record<string, string> = {
  'chat.send': 'realms.permChatSend',
  'post.create': 'realms.permPostCreate',
  'post.comment': 'realms.permPostComment',
  'media.upload': 'realms.permMediaUpload',
  'post.moderate': 'realms.permPostModerate',
  'chat.moderate': 'realms.permChatModerate',
  'members.invite': 'realms.permMembersInvite',
  'members.remove': 'realms.permMembersRemove',
  'members.role': 'realms.permMembersRole',
  'members.label': 'realms.permMembersLabel',
  'members.manage': 'realms.permMembersManage',
  'realm.manage': 'realms.permRealmManage',
}

type TriState = 'inherit' | 'allow' | 'deny'

/**
 * The built-in tier template (realm.defaultPermission): owners may do
 * everything, moderators manage members but not the realm, and normal members
 * only contribute content. A matrix cell that reads "inherit" falls back to
 * this, so the hint can say what inheriting actually means.
 */
function tierDefault(role: number, key: string): boolean {
  if (role === 100) return true
  if (role === 50)
    return (
      key !== 'realm.manage'
    )
  return ['chat.send', 'post.create', 'post.comment', 'media.upload'].includes(key)
}

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const notice = useNoticeStore()

const slug = computed(() => String(route.params.slug))

const loading = ref(true)
const busy = ref(false)
const loadError = ref('')

const realm = ref<AdminRealm | null>(null)
const membership = ref<RealmMember | null>(null)
const effective = ref<Record<string, boolean>>({})

const tab = ref('overview')

const isMember = computed(() => membership.value !== null)
const isOwner = computed(() => membership.value?.role === 100)
const canManageRealm = computed(() => effective.value['realm.manage'] === true)
const canManageMembers = computed(() => effective.value['members.manage'] === true)
const canRemoveMembers = computed(() => effective.value['members.remove'] === true)
const canAssignRoles = computed(() => effective.value['members.role'] === true)

const tabs = computed<ConsoleTab[]>(() => {
  const list: ConsoleTab[] = [{ key: 'overview', label: t('realms.tabsOverview') }]
  if (isMember.value) {
    list.push(
      { key: 'members', label: t('realms.tabsMembers') },
      { key: 'groups', label: t('realms.tabsGroups') },
      { key: 'permissions', label: t('realms.tabsPermissions') },
    )
  }
  return list
})

function roleLabel(role: number): string {
  if (role >= 100) return t('realms.roleOwner')
  if (role >= 50) return t('realms.roleModerator')
  return t('realms.roleNormal')
}

/** Locale label for a grant key; an unknown key renders as itself. */
function permLabel(key: string): string {
  return t(PERMISSION_LABELS[key] ?? key)
}

function matrixCell(level: number, key: string): TriState {
  return roleMatrix[String(level)]?.[key] ?? 'inherit'
}

function setMatrixCell(level: number, key: string, value: string | number) {
  const matrix = roleMatrix[String(level)]
  if (matrix) matrix[key] = (value === 'deny' ? 'deny' : value === 'allow' ? 'allow' : 'inherit') as TriState
}

function overrideCell(key: string): TriState {
  return grantsMatrix.value[key] ?? 'inherit'
}

function setOverrideCell(key: string, value: string | number) {
  grantsMatrix.value[key] = (value === 'deny' ? 'deny' : value === 'allow' ? 'allow' : 'inherit') as TriState
}

function memberName(member: RealmMember | RealmGroupMember): string {
  return (
    ('nick' in member && member.nick) ||
    member.account?.nick ||
    member.account?.name ||
    member.account_id.slice(0, 8)
  )
}

async function load() {
  loading.value = true
  loadError.value = ''
  membership.value = null
  effective.value = {}
  tab.value = 'overview'
  try {
    realm.value = await realmApi.get(slug.value)
    // A non-member sees the overview only; both reads are expected to 403/404.
    membership.value = await realmApi.membership(slug.value).catch(() => null)
    if (membership.value) {
      const resolved = await realmApi.effectivePermissions(slug.value).catch(() => null)
      effective.value = resolved?.permissions ?? {}
    }
    openSettings()
    await Promise.all([loadMembers(), loadGroups(), loadRoleGrants()])
  } catch (caught) {
    loadError.value =
      caught instanceof StargateError
        ? caught.message
        : t('realms.unknownRealm')
    realm.value = null
  } finally {
    loading.value = false
  }
}

// ── overview ──

const settingsForm = ref({
  name: '',
  description: '',
  is_public: false,
  is_community: false,
})
const settingsReady = ref(false)

function openSettings() {
  const entity = realm.value
  if (!entity) return
  settingsForm.value = {
    name: entity.name,
    description: entity.description,
    is_public: entity.is_public,
    is_community: entity.is_community,
  }
  settingsReady.value = true
}

async function saveSettings() {
  if (!settingsForm.value.name.trim()) return
  busy.value = true
  try {
    realm.value = await realmApi.update(slug.value, {
      name: settingsForm.value.name.trim(),
      description: settingsForm.value.description.trim(),
      is_public: settingsForm.value.is_public,
      is_community: settingsForm.value.is_community,
    })
    notice.ok(t('realms.noticeUpdated'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function leaveRealm() {
  busy.value = true
  try {
    await realmApi.leave(slug.value)
    notice.ok(t('realms.noticeLeft'))
    router.push('/realms')
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
    confirm.value = null
  }
}

async function deleteRealm() {
  busy.value = true
  try {
    await realmApi.delete(slug.value)
    notice.ok(t('realms.noticeDeleted'))
    router.push('/realms')
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
    confirm.value = null
  }
}

// ── members ──

const members = ref<RealmMember[]>([])
const memberTotal = ref(0)
const memberQuery = ref('')
const memberLoading = ref(false)

async function loadMembers(reset = true) {
  memberLoading.value = true
  try {
    const page = await realmApi.members(slug.value, {
      take: 20,
      offset: reset ? 0 : members.value.length,
      query: memberQuery.value || undefined,
    })
    memberTotal.value = page.total
    members.value = reset ? page.items : [...members.value, ...page.items]
  } catch {
    members.value = []
    memberTotal.value = 0
  } finally {
    memberLoading.value = false
  }
}

async function changeRole(member: RealmMember, role: number) {
  busy.value = true
  try {
    await realmApi.setMemberRole(slug.value, member.account_id, role)
    member.role = role
    notice.ok(t('realms.noticeRoleUpdated'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

// ── groups ──

const groups = ref<RealmGroup[]>([])
const groupsLoading = ref(false)
const expandedGroupId = ref<string | null>(null)
const groupMembersMap = reactive<Record<string, RealmGroupMember[]>>({})
const groupAddAccount = ref('')
const groupCreateOpen = ref(false)
const groupForm = ref({ name: '', description: '' })

async function loadGroups() {
  if (!isMember.value) {
    groups.value = []
    return
  }
  groupsLoading.value = true
  try {
    groups.value = await realmApi.groups(slug.value)
  } catch {
    groups.value = []
  } finally {
    groupsLoading.value = false
  }
}

async function toggleGroup(group: RealmGroup) {
  expandedGroupId.value = expandedGroupId.value === group.id ? null : group.id
  if (expandedGroupId.value && !groupMembersMap[group.id]) {
    try {
      groupMembersMap[group.id] = await realmApi.groupMembers(slug.value, group.id)
    } catch {
      groupMembersMap[group.id] = []
    }
  }
}

async function createGroup() {
  if (!groupForm.value.name.trim()) return
  busy.value = true
  try {
    const group = await realmApi.createGroup(slug.value, {
      name: groupForm.value.name.trim(),
      description: groupForm.value.description.trim() || undefined,
    })
    groups.value = [...groups.value, group]
    groupForm.value = { name: '', description: '' }
    groupCreateOpen.value = false
    notice.ok(t('realms.noticeGroupCreated'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function addGroupMember(group: RealmGroup) {
  const accountId = groupAddAccount.value
  if (!accountId) return
  busy.value = true
  try {
    await realmApi.addGroupMember(slug.value, group.id, accountId)
    const member = members.value.find((row) => row.account_id === accountId)
    groupMembersMap[group.id] = [
      ...(groupMembersMap[group.id] ?? []),
      {
        group_id: group.id,
        account_id: accountId,
        account: member?.account,
      },
    ]
    group.member_count += 1
    groupAddAccount.value = ''
    notice.ok(t('realms.noticeGroupMemberAdded'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function removeGroupMember(group: RealmGroup, accountId: string) {
  busy.value = true
  try {
    await realmApi.removeGroupMember(slug.value, group.id, accountId)
    groupMembersMap[group.id] = (groupMembersMap[group.id] ?? []).filter(
      (row) => row.account_id !== accountId,
    )
    group.member_count = Math.max(0, group.member_count - 1)
    notice.ok(t('realms.noticeGroupMemberRemoved'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function deleteGroup(group: RealmGroup) {
  busy.value = true
  try {
    await realmApi.deleteGroup(slug.value, group.id)
    groups.value = groups.value.filter((row) => row.id !== group.id)
    delete groupMembersMap[group.id]
    expandedGroupId.value = null
    notice.ok(t('realms.noticeGroupDeleted'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
    confirm.value = null
  }
}

// ── grants: the tri-state matrix shared by roles, users and groups ──

const roleMatrix = reactive<Record<string, Record<string, TriState>>>({})
// Seeded eagerly so the matrix cells always bind to a live object even in the
// moment before the grant read lands.
for (const level of ROLE_LEVELS) roleMatrix[String(level)] = emptyMatrix()

function emptyMatrix(): Record<string, TriState> {
  return Object.fromEntries(PERMISSION_KEYS.map((key) => [key, 'inherit']))
}

async function loadRoleGrants() {
  if (!canManageRealm.value) return
  try {
    const levels = await realmApi.roleGrants(slug.value)
    for (const level of ROLE_LEVELS) {
      const matrix = emptyMatrix()
      const row = levels.find((entry) => entry.role_level === level)
      for (const grant of row?.grants ?? []) {
        if (grant.key in matrix) matrix[grant.key] = grant.effect
      }
      roleMatrix[String(level)] = matrix
    }
  } catch {
    for (const level of ROLE_LEVELS) roleMatrix[String(level)] = emptyMatrix()
  }
}

async function saveRoleGrants() {
  busy.value = true
  try {
    for (const level of ROLE_LEVELS) {
      const matrix = roleMatrix[String(level)] ?? emptyMatrix()
      const grants = PERMISSION_KEYS.filter((key) => matrix[key] !== 'inherit').map((key) => ({
        key,
        effect: matrix[key] as 'allow' | 'deny',
      }))
      await realmApi.setRoleGrants(slug.value, level, grants)
    }
    notice.ok(t('realms.noticeGrantsSaved'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

// One dialog serves both the per-user overrides and the per-group grants:
// the wire shapes and the tri-state edit model are identical.
const grantsDialog = ref<null | { kind: 'user' | 'group'; id: string; name: string }>(null)
const grantsMatrix = ref<Record<string, TriState>>(emptyMatrix())

async function openUserGrants(member: RealmMember) {
  grantsDialog.value = { kind: 'user', id: member.account_id, name: memberName(member) }
  grantsMatrix.value = emptyMatrix()
  try {
    const grants = (await realmApi.userGrants(slug.value, member.account_id))?.grants ?? []
    for (const grant of grants) {
      if (grant.key in grantsMatrix.value) grantsMatrix.value[grant.key] = grant.effect
    }
  } catch {
    // An absent set reads as "everything inherits", which is also the reply.
  }
}

async function openGroupGrants(group: RealmGroup) {
  grantsDialog.value = { kind: 'group', id: group.id, name: group.name }
  grantsMatrix.value = emptyMatrix()
  try {
    const grants = (await realmApi.groupGrants(slug.value, group.id)).grants ?? []
    for (const grant of grants) {
      if (grant.key in grantsMatrix.value) grantsMatrix.value[grant.key] = grant.effect
    }
  } catch {
    // See openUserGrants: absent means inherit.
  }
}

async function saveOverrides() {
  const dialog = grantsDialog.value
  if (!dialog) return
  busy.value = true
  try {
    const grants = PERMISSION_KEYS.filter((key) => grantsMatrix.value[key] !== 'inherit').map(
      (key) => ({ key, effect: grantsMatrix.value[key] as 'allow' | 'deny' }),
    )
    if (dialog.kind === 'user') {
      await realmApi.setUserGrants(slug.value, dialog.id, grants)
    } else {
      await realmApi.setGroupGrants(slug.value, dialog.id, grants)
    }
    grantsDialog.value = null
    notice.ok(t('realms.noticeGrantsSaved'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

// ── confirmations ──

const confirm = ref<null | { kind: 'realm' | 'member' | 'group'; id?: string }>(null)
const confirmTitle = computed(() => {
  if (confirm.value?.kind === 'realm') return t('realms.deleteConfirmTitle')
  if (confirm.value?.kind === 'group') return t('realms.deleteGroup')
  return t('realms.removeMemberConfirmTitle')
})
const confirmBody = computed(() => {
  if (confirm.value?.kind === 'realm') return t('realms.deleteConfirmBody')
  if (confirm.value?.kind === 'group') return t('realms.deleteGroupConfirmBody')
  return t('realms.removeMemberConfirmBody')
})
const confirmAction = computed(() =>
  confirm.value?.kind === 'realm' ? t('realms.deleteAction') : t('realms.removeMember'),
)

async function runConfirm() {
  if (!confirm.value) return
  if (confirm.value.kind === 'realm') return deleteRealm()
  if (confirm.value.kind === 'group') {
    const group = groups.value.find((row) => row.id === confirm.value?.id)
    if (group) return deleteGroup(group)
    return
  }
  const member = members.value.find((row) => row.account_id === confirm.value?.id)
  if (!member) return
  busy.value = true
  try {
    await realmApi.removeMember(slug.value, member.account_id)
    members.value = members.value.filter((row) => row.account_id !== member.account_id)
    memberTotal.value = Math.max(0, memberTotal.value - 1)
    notice.ok(t('realms.noticeMemberRemoved'))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
    confirm.value = null
  }
}

watch(
  slug,
  () => {
    void load()
  },
  { immediate: true },
)
watch(memberQuery, () => {
  void loadMembers()
})
</script>

<template>
  <div>
    <p v-if="loadError && !loading" class="note note-error mb-4">{{ loadError }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[2, 3]" />

    <template v-else-if="realm">
      <header class="mb-8 flex flex-wrap items-end justify-between gap-4">
        <div class="flex min-w-0 items-center gap-4">
          <AppMark :src="resolveFileUrl(realm.picture)" :name="realm.name" :size="56" />
          <div class="min-w-0">
            <h1 class="title truncate text-xl text-base-content sm:text-2xl">
              {{ realm.name }}
            </h1>
            <div class="mt-2 flex flex-wrap items-center gap-2">
              <span class="font-mono text-2xs text-faint">/{{ realm.slug }}</span>
              <span v-if="realm.is_public" class="chip">{{ t('realms.public') }}</span>
              <span v-if="realm.is_community" class="chip">{{ t('realms.community') }}</span>
              <span v-if="isMember" class="chip">{{ roleLabel(membership!.role) }}</span>
            </div>
          </div>
        </div>
        <div class="flex items-center gap-2">
          <button
            v-if="isMember && !isOwner"
            type="button"
            class="btn btn-ghost btn-sm text-error"
            :disabled="busy"
            @click="leaveRealm()"
          >
            {{ t('realms.leave') }}
          </button>
          <button
            v-if="isOwner"
            type="button"
            class="btn btn-ghost btn-sm text-error"
            :disabled="busy"
            @click="confirm = { kind: 'realm' }"
          >
            {{ t('realms.deleteAction') }}
          </button>
        </div>
      </header>

      <TabBox :tabs="tabs" :active="tab" :label="t('realms.title')" @select="tab = $event" />

      <!-- ── Overview ── -->
      <div v-if="tab === 'overview'" class="space-y-6">
        <ConsolePanel :icon="Settings16" :title="t('realms.tabsOverview')">
          <p v-if="realm.description" class="voice max-w-2xl">{{ realm.description }}</p>
          <dl class="mt-5 grid gap-x-8 gap-y-3 text-xs sm:grid-cols-2">
            <div class="flex justify-between gap-4 border-b border-base-300/60 pb-2">
              <dt class="text-faint">{{ t('realms.joinedAt') }}</dt>
              <dd class="text-base-content">{{ relative(realm.created_at) }}</dd>
            </div>
            <div class="flex justify-between gap-4 border-b border-base-300/60 pb-2">
              <dt class="text-faint">{{ t('realms.boostLevel', { level: realm.boost_level }) }}</dt>
              <dd class="text-base-content">{{ realm.boost_points }}</dd>
            </div>
          </dl>
          <p v-if="!isMember" class="mt-4 text-xs text-faint">{{ t('realms.notMember') }}</p>
        </ConsolePanel>

        <ConsolePanel v-if="canManageRealm && settingsReady" :icon="Settings16" :title="t('realms.settingsTitle')">
          <form class="space-y-3" @submit.prevent="saveSettings">
            <div class="grid gap-3 sm:grid-cols-2">
              <TextField id="realm-detail-name" v-model="settingsForm.name" :label="t('realms.name')" />
              <TextField
                id="realm-detail-description"
                v-model="settingsForm.description"
                :label="t('realms.descriptionField')"
              />
            </div>
            <div class="flex items-center gap-4 text-xs text-dim">
              <label class="flex items-center gap-2">
                <input
                  v-model="settingsForm.is_public"
                  type="checkbox"
                  class="checkbox checkbox-xs"
                />
                {{ t('realms.visiblePublic') }}
              </label>
              <label class="flex items-center gap-2">
                <input
                  v-model="settingsForm.is_community"
                  type="checkbox"
                  class="checkbox checkbox-xs"
                />
                {{ t('realms.community') }}
              </label>
            </div>
            <div class="flex justify-end">
              <button type="submit" class="btn btn-primary btn-sm" :disabled="busy">
                {{ t('realms.saveSettings') }}
              </button>
            </div>
          </form>
        </ConsolePanel>

        <ConsolePanel v-if="isMember" :icon="TrashCan16" :title="t('realms.dangerTitle')">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <p class="voice max-w-xl">{{ t('realms.leaveHint') }}</p>
            <button
              v-if="!isOwner"
              type="button"
              class="btn btn-outline btn-sm text-error"
              :disabled="busy"
              @click="leaveRealm()"
            >
              {{ t('realms.leave') }}
            </button>
          </div>
        </ConsolePanel>
      </div>

      <!-- ── Members ── -->
      <div v-else-if="tab === 'members'" class="space-y-4">
        <ConsolePanel :icon="Group16" :title="t('realms.tabsMembers')" :note="String(memberTotal)">
          <TextField
            v-model="memberQuery"
            bare
            :placeholder="t('realms.memberSearch')"
            :aria-label="t('realms.memberSearch')"
            :suffix-icon="Search16"
            root-class="mb-3 max-w-xs"
          />
          <div v-if="members.length" class="space-y-2">
            <div v-for="member in members" :key="member.account_id" class="row-tile">
              <UserAvatar
                :src="accountAvatar(member.account)"
                :name="memberName(member)"
                size="sm"
              />
              <div class="min-w-0 flex-1">
                <p class="truncate text-[13px] font-semibold text-base-content">
                  {{ memberName(member) }}
                </p>
                <p class="mt-0.5 text-2xs text-faint">
                  {{ t('realms.joinedOn', { date: relative(member.joined_at) }) }}
                </p>
              </div>
              <span v-if="member.role >= 100" class="chip">{{ roleLabel(member.role) }}</span>
              <template v-else-if="isMember">
                <TextField
                  v-if="canAssignRoles"
                  :model-value="member.role"
                  number
                  bare
                  as="select"
                  size="xs"
                  :aria-label="t('realms.changeRole')"
                  :disabled="busy"
                  class="w-32"
                  @update:model-value="changeRole(member, Number($event))"
                >
                  <option :value="0">{{ t('realms.roleNormal') }}</option>
                  <option :value="50">{{ t('realms.roleModerator') }}</option>
                </TextField>
                <button
                  v-if="canManageRealm"
                  type="button"
                  class="btn btn-ghost btn-xs"
                  :disabled="busy"
                  @click="openUserGrants(member)"
                >
                  {{ t('realms.grantsTitle') }}
                </button>
                <button
                  v-if="canRemoveMembers"
                  type="button"
                  class="btn btn-ghost btn-xs text-error"
                  :disabled="busy"
                  @click="confirm = { kind: 'member', id: member.account_id }"
                >
                  {{ t('realms.removeMember') }}
                </button>
              </template>
            </div>
          </div>
          <EmptyState v-else-if="!memberLoading" :title="t('realms.noMembers')" />
          <div v-if="members.length < memberTotal" class="mt-3 flex justify-center">
            <button
              type="button"
              class="btn btn-ghost btn-xs"
              :disabled="memberLoading"
              @click="loadMembers(false)"
            >
              {{ memberLoading ? t('common.loading') : t('realms.loadMore') }}
            </button>
          </div>
          <p v-if="canManageMembers" class="mt-3 text-2xs text-faint">
            {{ t('realms.roleChangeHint') }}
          </p>
        </ConsolePanel>
      </div>

      <!-- ── Groups ── -->
      <div v-else-if="tab === 'groups'" class="space-y-4">
        <ConsolePanel :icon="Group16" :title="t('realms.groupsTitle')">
          <template #header>
            <button
              v-if="canManageMembers"
              type="button"
              class="btn btn-outline btn-xs"
              :disabled="busy"
              @click="groupCreateOpen = true"
            >
              {{ t('realms.groupCreate') }}
            </button>
          </template>
          <div v-if="groups.length" class="space-y-2">
            <div v-for="group in groups" :key="group.id" class="rounded-card bg-raised">
              <button
                type="button"
                class="flex w-full items-center gap-3 px-3.5 py-3 text-left"
                :aria-expanded="expandedGroupId === group.id"
                @click="toggleGroup(group)"
              >
                <div class="min-w-0 flex-1">
                  <p class="truncate text-[13px] font-semibold text-base-content">
                    {{ group.name }}
                  </p>
                  <p v-if="group.description" class="mt-0.5 truncate text-2xs text-dim">
                    {{ group.description }}
                  </p>
                </div>
                <span class="chip">{{ t('realms.memberCount', { count: group.member_count }) }}</span>
                <button
                  v-if="canManageRealm"
                  type="button"
                  class="btn btn-ghost btn-xs"
                  :disabled="busy"
                  @click.stop="openGroupGrants(group)"
                >
                  {{ t('realms.grantsTitle') }}
                </button>
                <button
                  v-if="canManageMembers"
                  type="button"
                  class="btn btn-ghost btn-xs text-error"
                  :disabled="busy"
                  @click.stop="confirm = { kind: 'group', id: group.id }"
                >
                  {{ t('realms.deleteGroup') }}
                </button>
              </button>
              <div v-if="expandedGroupId === group.id" class="border-t border-base-300/60 px-3.5 py-3">
                <p class="text-2xs font-semibold text-faint">{{ t('realms.groupMembers') }}</p>
                <div v-if="(groupMembersMap[group.id] ?? []).length" class="mt-2 space-y-1.5">
                  <div
                    v-for="row in groupMembersMap[group.id]"
                    :key="row.account_id"
                    class="flex items-center gap-2"
                  >
                    <UserAvatar
                      :src="accountAvatar(row.account)"
                      :name="memberName(row)"
                      size="sm"
                    />
                    <span class="min-w-0 flex-1 truncate text-xs text-base-content">
                      {{ memberName(row) }}
                    </span>
                    <button
                      v-if="canManageMembers"
                      type="button"
                      class="btn btn-ghost btn-2xs text-error"
                      :disabled="busy"
                      @click="removeGroupMember(group, row.account_id)"
                    >
                      {{ t('realms.removeGroupMember') }}
                    </button>
                  </div>
                </div>
                <p v-else class="mt-2 text-xs text-faint">{{ t('realms.noGroupMembers') }}</p>
                <div v-if="canManageMembers" class="mt-3 flex items-end gap-2">
                  <TextField
                    v-model="groupAddAccount"
                    bare
                    as="select"
                    size="xs"
                    :aria-label="t('realms.addMember')"
                    root-class="max-w-xs flex-1"
                  >
                    <option value="" disabled>{{ t('realms.addMember') }}</option>
                    <option
                      v-for="candidate in members.filter(
                        (row) => !(groupMembersMap[group.id] ?? []).some((m) => m.account_id === row.account_id),
                      )"
                      :key="candidate.account_id"
                      :value="candidate.account_id"
                    >
                      {{ memberName(candidate) }}
                    </option>
                  </TextField>
                  <button
                    type="button"
                    class="btn btn-outline btn-xs"
                    :disabled="busy || !groupAddAccount.trim()"
                    @click="addGroupMember(group)"
                  >
                    {{ t('realms.addMember') }}
                  </button>
                </div>
              </div>
            </div>
          </div>
          <EmptyState v-else-if="!groupsLoading" :title="t('realms.noGroups')" />
        </ConsolePanel>
      </div>

      <!-- ── Permissions ── -->
      <div v-else-if="tab === 'permissions'" class="space-y-4">
        <ConsolePanel :icon="Locked16" :title="t('realms.permissionsTitle')">
          <p class="voice mb-4 max-w-2xl">{{ t('realms.permissionsHint') }}</p>
          <div v-if="canManageRealm" class="overflow-x-auto">
            <table class="w-full text-left text-xs">
              <thead>
                <tr class="border-b border-base-300/60 text-2xs text-faint">
                  <th class="pb-2 pr-4 font-medium">{{ t('realms.roleLevelColumn') }}</th>
                  <th v-for="level in ROLE_LEVELS" :key="level" class="pb-2 pr-4 font-medium">
                    {{ roleLabel(level) }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="key in PERMISSION_KEYS"
                  :key="key"
                  class="border-b border-base-300/40 last:border-0"
                >
                  <th class="py-2 pr-4 font-medium text-base-content">
                    {{ permLabel(key) }}
                  </th>
                  <td v-for="level in ROLE_LEVELS" :key="level" class="py-2 pr-4">
                    <TextField
                      :model-value="matrixCell(level, key)"
                      bare
                      as="select"
                      size="xs"
                      :aria-label="`${permLabel(key)} · ${roleLabel(level)}`"
                      class="w-28"
                      @update:model-value="setMatrixCell(level, key, $event)"
                    >
                      <option value="inherit">
                        {{
                          t('realms.grantInherit') +
                          (tierDefault(level, key)
                            ? ` · ${t('realms.grantAllow')}`
                            : ` · ${t('realms.grantDeny')}`)
                        }}
                      </option>
                      <option value="allow">{{ t('realms.grantAllow') }}</option>
                      <option value="deny">{{ t('realms.grantDeny') }}</option>
                    </TextField>
                  </td>
                </tr>
              </tbody>
            </table>
            <div class="mt-4 flex justify-end">
              <button type="button" class="btn btn-primary btn-sm" :disabled="busy" @click="saveRoleGrants">
                {{ t('realms.saveGrants') }}
              </button>
            </div>
          </div>
          <EmptyState v-else :title="t('realms.permissionsTitle')" :body="t('realms.notMember')" />
        </ConsolePanel>
      </div>
    </template>

    <!-- Create-group modal -->
    <dialog v-if="groupCreateOpen" class="modal modal-open" aria-modal="true">
      <div class="modal-box max-w-lg overflow-hidden p-0">
        <div class="bg-base-200/40 px-6 py-5">
          <h2 class="text-sm font-semibold text-base-content">{{ t('realms.groupCreateTitle') }}</h2>
        </div>
        <form class="px-6 py-5" @submit.prevent="createGroup">
          <div class="grid gap-3">
            <TextField id="group-name" v-model="groupForm.name" :label="t('realms.name')" />
            <TextField
              id="group-description"
              v-model="groupForm.description"
              :label="t('realms.descriptionField')"
            />
          </div>
          <div class="mt-5 flex justify-end gap-2">
            <button type="button" class="btn btn-ghost btn-sm" :disabled="busy" @click="groupCreateOpen = false">
              {{ t('common.cancel') }}
            </button>
            <button
              type="submit"
              class="btn btn-primary btn-sm"
              :disabled="busy || !groupForm.name.trim()"
            >
              {{ t('realms.groupCreate') }}
            </button>
          </div>
        </form>
      </div>
      <button
        type="button"
        class="modal-backdrop bg-black/60"
        :aria-label="t('common.close')"
        @click="groupCreateOpen = false"
      />
    </dialog>

    <!-- Per-user / per-group grant overrides -->
    <dialog v-if="grantsDialog" class="modal modal-open" aria-modal="true">
      <div class="modal-box max-w-lg overflow-hidden p-0">
        <div class="bg-base-200/40 px-6 py-5">
          <h2 class="text-sm font-semibold text-base-content">
            {{ t('realms.grantsTitle') }} · {{ grantsDialog.name }}
          </h2>
          <p class="mt-1 text-2xs text-faint">{{ t('realms.grantsHint') }}</p>
        </div>
        <div class="max-h-[60vh] space-y-1.5 overflow-y-auto px-6 py-5">
          <div
            v-for="key in PERMISSION_KEYS"
            :key="key"
            class="flex items-center justify-between gap-4"
          >
            <span class="text-xs text-base-content">{{ permLabel(key) }}</span>
            <TextField
              :model-value="overrideCell(key)"
              bare
              as="select"
              size="xs"
              :aria-label="permLabel(key)"
              class="w-28"
              @update:model-value="setOverrideCell(key, $event)"
            >
              <option value="inherit">{{ t('realms.grantInherit') }}</option>
              <option value="allow">{{ t('realms.grantAllow') }}</option>
              <option value="deny">{{ t('realms.grantDeny') }}</option>
            </TextField>
          </div>
        </div>
        <footer class="flex items-center justify-end gap-2 bg-base-200/50 px-5 py-3">
          <button type="button" class="btn btn-ghost btn-sm" :disabled="busy" @click="grantsDialog = null">
            {{ t('common.cancel') }}
          </button>
          <button type="button" class="btn btn-primary btn-sm" :disabled="busy" @click="saveOverrides">
            {{ t('realms.saveGrants') }}
          </button>
        </footer>
      </div>
      <button
        type="button"
        class="modal-backdrop bg-black/60"
        :aria-label="t('common.cancel')"
        @click="grantsDialog = null"
      />
    </dialog>

    <ConfirmAction
      v-if="confirm"
      :title="confirmTitle"
      :body="confirmBody"
      :action="confirmAction"
      tone="error"
      :cancel-label="t('common.cancel')"
      :working-label="t('confirm.working')"
      :busy="busy"
      @confirm="runConfirm"
      @cancel="confirm = null"
    />
  </div>
</template>
