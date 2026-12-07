<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Earth16, Email16, Group16 } from '@carbon/icons-vue'

import { realmApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { AdminRealm, RealmInvite, RealmQuota } from '@/lib/api/types'
import { relative } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')
const realmOpen = ref(false)

const mine = ref<AdminRealm[]>([])
const publicRealms = ref<AdminRealm[]>([])
const invites = ref<RealmInvite[]>([])
const quota = ref<RealmQuota | null>(null)

const form = ref({
  slug: '',
  name: '',
  description: '',
  is_public: true,
  is_community: true,
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [myList, pubPage, invList, q] = await Promise.all([
      realmApi.mine().catch(() => []),
      realmApi.publicList({ take: 20 }).catch(() => ({ items: [], total: 0 })),
      realmApi.invites().catch(() => []),
      realmApi.quota().catch(() => null),
    ])
    mine.value = myList
    publicRealms.value = pubPage.items
    invites.value = invList
    quota.value = q
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function createRealm() {
  if (!form.value.slug.trim() || !form.value.name.trim()) return
  busy.value = true
  try {
    await realmApi.create({
      slug: form.value.slug.trim(),
      name: form.value.name.trim(),
      description: form.value.description.trim() || undefined,
      is_public: form.value.is_public,
      is_community: form.value.is_community,
    })
    form.value.slug = ''
    form.value.name = ''
    form.value.description = ''
    realmOpen.value = false
    notice.ok(t('realms.noticeCreated'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function respondInvite(slug: string, accept: boolean) {
  busy.value = true
  try {
    if (accept) await realmApi.acceptInvite(slug)
    else await realmApi.declineInvite(slug)
    notice.ok(accept ? t('realms.noticeJoined') : t('realms.noticeDeclined'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function joinRealm(slug: string) {
  busy.value = true
  try {
    await realmApi.join(slug)
    notice.ok(t('realms.noticeJoined'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function leaveRealm(slug: string) {
  busy.value = true
  try {
    await realmApi.leave(slug)
    notice.ok(t('realms.noticeLeft'))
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
    <PageHeader :title="t('realms.title')" :description="t('realms.description')">
      <template #actions>
        <button type="button" class="btn btn-primary btn-sm" @click="realmOpen = true">
          {{ t('realms.createAction') }}
        </button>
      </template>
    </PageHeader>

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2]" />

    <div v-else class="space-y-6">
      <ConsolePanel v-if="invites.length" :icon="Email16" :title="t('realms.invitesTitle')">
        <div class="space-y-2">
          <div
            v-for="(inv, idx) in invites"
            :key="inv.id || inv.slug || idx"
            class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-3.5 py-3"
          >
            <div class="flex min-w-0 items-center gap-3">
              <span class="monogram" aria-hidden="true">
                {{ (inv.realm?.name || inv.slug || 'R').slice(0, 1).toUpperCase() }}
              </span>
              <div class="min-w-0">
                <p class="truncate text-[13px] font-semibold text-base-content">
                  {{ inv.realm?.name || inv.slug }}
                </p>
                <p class="mt-0.5 font-mono text-2xs text-faint">
                  /{{ inv.realm?.slug || inv.slug }}
                </p>
              </div>
            </div>
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="btn btn-primary btn-xs"
                :disabled="busy"
                @click="respondInvite(inv.realm?.slug || inv.slug || '', true)"
              >
                {{ t('realms.accept') }}
              </button>
              <button
                type="button"
                class="btn btn-ghost btn-xs"
                :disabled="busy"
                @click="respondInvite(inv.realm?.slug || inv.slug || '', false)"
              >
                {{ t('realms.decline') }}
              </button>
            </div>
          </div>
        </div>
      </ConsolePanel>

      <ConsolePanel
        :icon="Group16"
        :title="t('realms.myRealmsTitle')"
        :note="
          quota && quota.limit !== undefined
            ? `${quota.owned ?? mine.length} / ${quota.limit}`
            : undefined
        "
      >
        <div v-if="mine.length" class="grid gap-3 md:grid-cols-2">
          <article v-for="realm in mine" :key="realm.id" class="rounded-card bg-raised p-4">
            <div class="flex items-start gap-3">
              <span class="monogram" aria-hidden="true">
                {{ realm.name.slice(0, 1).toUpperCase() }}
              </span>
              <div class="min-w-0 flex-1">
                <p class="truncate text-[13px] font-semibold text-base-content">
                  {{ realm.name }}
                </p>
                <p class="mt-0.5 font-mono text-2xs text-faint">/{{ realm.slug }}</p>
              </div>
              <button
                type="button"
                class="btn btn-ghost btn-xs text-error"
                :disabled="busy"
                @click="leaveRealm(realm.slug)"
              >
                {{ t('realms.leave') }}
              </button>
            </div>
            <p
              v-if="realm.description"
              class="mt-3 line-clamp-2 text-xs leading-relaxed text-dim"
            >
              {{ realm.description }}
            </p>
            <div class="mt-3 flex flex-wrap gap-1.5">
              <span v-if="realm.is_public" class="chip">{{ t('realms.public') }}</span>
              <span v-if="realm.is_community" class="chip">{{ t('realms.community') }}</span>
            </div>
          </article>
        </div>
        <EmptyState
          v-else
          :icon="Group16"
          :title="t('realms.noMyRealms')"
          :body="t('realms.description')"
        >
          <button type="button" class="btn btn-primary btn-sm" @click="realmOpen = true">
            {{ t('realms.createAction') }}
          </button>
        </EmptyState>
      </ConsolePanel>

      <ConsolePanel :icon="Earth16" :title="t('realms.publicRealmsTitle')">
        <div v-if="publicRealms.length" class="space-y-2">
          <div
            v-for="realm in publicRealms"
            :key="realm.id"
            class="row-tile"
          >
            <span class="monogram" aria-hidden="true">
              {{ realm.name.slice(0, 1).toUpperCase() }}
            </span>
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2">
                <p class="truncate text-[13px] font-semibold text-base-content">{{ realm.name }}</p>
                <span class="font-mono text-2xs text-faint">/{{ realm.slug }}</span>
              </div>
              <p v-if="realm.description" class="mt-0.5 truncate text-2xs text-dim">
                {{ realm.description }}
              </p>
              <p class="mt-0.5 text-2xs text-faint">{{ relative(realm.created_at) }}</p>
            </div>
            <button
              type="button"
              class="btn btn-outline btn-xs"
              :disabled="busy"
              @click="joinRealm(realm.slug)"
            >
              {{ t('realms.join') }}
            </button>
          </div>
        </div>
        <EmptyState
          v-else
          :icon="Earth16"
          :title="t('realms.noPublicRealms')"
          :body="t('realms.description')"
        />
      </ConsolePanel>
    </div>

    <dialog
      v-if="realmOpen"
      class="modal modal-open"
      aria-modal="true"
      aria-labelledby="new-realm-title"
    >
      <div class="modal-box max-w-lg overflow-hidden p-0">
        <div class="bg-base-200/40 px-6 py-5">
          <h2 id="new-realm-title" class="text-sm font-semibold text-base-content">
            {{ t('realms.createTitle') }}
          </h2>
        </div>
        <form class="px-6 py-5" @submit.prevent="createRealm">
          <div class="grid gap-3 sm:grid-cols-2">
            <TextField
              id="realm-slug"
              v-model="form.slug"
              :label="t('realms.slug')"
              placeholder="my-realm"
              control-class="font-mono"
            />
            <TextField id="realm-name" v-model="form.name" :label="t('realms.name')" />
          </div>
          <TextField
            id="realm-desc"
            v-model="form.description"
            root-class="mt-3"
            :label="t('realms.descriptionField')"
          />
          <div class="mt-4 flex items-center gap-4 text-xs text-dim">
            <label class="flex items-center gap-2">
              <input v-model="form.is_public" type="checkbox" class="checkbox checkbox-xs" />
              {{ t('realms.public') }}
            </label>
            <label class="flex items-center gap-2">
              <input v-model="form.is_community" type="checkbox" class="checkbox checkbox-xs" />
              {{ t('realms.community') }}
            </label>
          </div>
          <div class="mt-5 flex justify-end gap-2">
            <button
              type="button"
              class="btn btn-ghost btn-sm"
              :disabled="busy"
              @click="realmOpen = false"
            >
              {{ t('common.cancel') }}
            </button>
            <button
              type="submit"
              class="btn btn-primary btn-sm"
              :disabled="busy || !form.slug.trim() || !form.name.trim()"
            >
              {{ busy ? t('common.saving') : t('realms.createAction') }}
            </button>
          </div>
        </form>
      </div>
      <button
        type="button"
        class="modal-backdrop bg-black/60"
        :aria-label="t('common.close')"
        @click="realmOpen = false"
      />
    </dialog>
  </div>
</template>
