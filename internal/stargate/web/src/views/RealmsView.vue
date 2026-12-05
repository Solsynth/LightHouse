<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { realmApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { AdminRealm, RealmInvite, RealmQuota } from '@/lib/api/types'
import { relative } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')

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
    <PageHeader :title="t('realms.title')" :description="t('realms.description')" />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2]" />

    <div v-else class="space-y-6">
      <ConsolePanel v-if="invites.length" :title="t('realms.invitesTitle')">
        <div class="space-y-2">
          <div
            v-for="(inv, idx) in invites"
            :key="inv.id || inv.slug || idx"
            class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <div>
              <p class="font-medium text-base-content">
                {{ inv.realm?.name || inv.slug }}
              </p>
              <p class="font-mono text-2xs text-faint">{{ inv.realm?.slug || inv.slug }}</p>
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
        :title="t('realms.myRealmsTitle')"
        :note="
          quota && quota.limit !== undefined
            ? `${quota.owned ?? mine.length} / ${quota.limit}`
            : undefined
        "
      >
        <div v-if="mine.length" class="space-y-2.5">
          <div
            v-for="realm in mine"
            :key="realm.id"
            class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <span class="font-medium text-base-content">{{ realm.name }}</span>
                <span class="font-mono text-2xs text-faint">/{{ realm.slug }}</span>
                <span v-if="realm.is_public" class="chip">{{ t('realms.public') }}</span>
              </div>
              <p v-if="realm.description" class="mt-0.5 truncate text-2xs text-dim">
                {{ realm.description }}
              </p>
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
        </div>
        <p v-else class="text-xs text-faint">{{ t('realms.noMyRealms') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('realms.createTitle')">
        <form class="grid gap-3 sm:grid-cols-2" @submit.prevent="createRealm">
          <TextField
            id="realm-slug"
            v-model="form.slug"
            :label="t('realms.slug')"
            placeholder="my-realm"
            control-class="font-mono"
          />
          <TextField id="realm-name" v-model="form.name" :label="t('realms.name')" />
          <TextField
            id="realm-desc"
            v-model="form.description"
            root-class="sm:col-span-2"
            :label="t('realms.descriptionField')"
          />
          <div class="flex items-center gap-4 text-xs text-dim sm:col-span-2">
            <label class="flex items-center gap-2">
              <input v-model="form.is_public" type="checkbox" class="checkbox checkbox-xs" />
              {{ t('realms.public') }}
            </label>
            <label class="flex items-center gap-2">
              <input v-model="form.is_community" type="checkbox" class="checkbox checkbox-xs" />
              {{ t('realms.community') }}
            </label>
          </div>
          <div class="sm:col-span-2">
            <button
              type="submit"
              class="btn btn-primary"
              :disabled="busy || !form.slug.trim() || !form.name.trim()"
            >
              {{ t('realms.createAction') }}
            </button>
          </div>
        </form>
      </ConsolePanel>

      <ConsolePanel :title="t('realms.publicRealmsTitle')">
        <div v-if="publicRealms.length" class="space-y-2.5">
          <div
            v-for="realm in publicRealms"
            :key="realm.id"
            class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <span class="font-medium text-base-content">{{ realm.name }}</span>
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
        <p v-else class="text-xs text-faint">{{ t('realms.noPublicRealms') }}</p>
      </ConsolePanel>
    </div>
  </div>
</template>
