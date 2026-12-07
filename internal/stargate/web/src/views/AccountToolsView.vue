<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Earth16, Receipt16, Time16, Tools16, Wallet16 } from '@carbon/icons-vue'

import { ipCheckApi, nfcApi, purchasesApi, rewindApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type {
  AffiliationSpell,
  IpCheckResponse,
  NameChangeCardStatus,
  NfcTag,
  RewindEntry,
} from '@/lib/api/types'
import { MODULES } from '@/lib/modules'
import { useModulesStore } from '@/stores/modules'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import AccountNav from '@/components/AccountNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'
import CopyButton from '@/components/CopyButton.vue'

const { t } = useI18n()
const modules = useModulesStore()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')

const hasNfc = computed(() => modules.hasAll([MODULES.nfc]))
const hasPurchases = computed(() => modules.hasAll([MODULES.purchases]))
const hasRewind = computed(() => modules.hasAll([MODULES.rewind]))
const hasIpCheck = computed(() => modules.hasAll([MODULES.ipCheck]))

const nfcTags = ref<NfcTag[]>([])
const claimUid = ref('')
const claimLabel = ref('')

const affiliations = ref<AffiliationSpell[]>([])
const nameChangeCard = ref<NameChangeCardStatus | null>(null)
const newAccountName = ref('')

const rewinds = ref<RewindEntry[]>([])
const ipInfo = ref<IpCheckResponse | null>(null)

async function load() {
  loading.value = true
  error.value = ''
  try {
    const tasks: Promise<unknown>[] = []
    if (hasNfc.value) {
      tasks.push(nfcApi.tags().then((v) => (nfcTags.value = v)).catch(() => {}))
    }
    if (hasPurchases.value) {
      tasks.push(
        purchasesApi.affiliations().then((v) => (affiliations.value = v)).catch(() => {}),
        purchasesApi.nameChangeCard().then((v) => (nameChangeCard.value = v)).catch(() => {}),
      )
    }
    if (hasRewind.value) {
      tasks.push(rewindApi.mine().then((v) => (rewinds.value = v)).catch(() => {}))
    }
    if (hasIpCheck.value) {
      tasks.push(ipCheckApi.check().then((v) => (ipInfo.value = v)).catch(() => {}))
    }
    await Promise.all(tasks)
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function claimNfc() {
  if (!claimUid.value.trim()) return
  busy.value = true
  try {
    await nfcApi.claim({ uid: claimUid.value.trim(), label: claimLabel.value.trim() || undefined })
    claimUid.value = ''
    claimLabel.value = ''
    notice.ok(t('tools.noticeNfcClaimed'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function lockNfc(id: string) {
  busy.value = true
  try {
    await nfcApi.lock(id)
    notice.ok(t('tools.noticeNfcLocked'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function deleteNfc(id: string) {
  busy.value = true
  try {
    await nfcApi.delete(id)
    notice.ok(t('tools.noticeNfcDeleted'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function createAffiliation() {
  busy.value = true
  try {
    await purchasesApi.createAffiliation()
    notice.ok(t('tools.noticeInviteCreated'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function deleteAffiliation(id: string) {
  busy.value = true
  try {
    await purchasesApi.deleteAffiliation(id)
    notice.ok(t('tools.noticeInviteDeleted'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function useNameChangeCard() {
  if (!newAccountName.value.trim()) return
  busy.value = true
  try {
    await purchasesApi.useNameChangeCard(newAccountName.value.trim())
    newAccountName.value = ''
    notice.ok(t('tools.noticeNameChanged'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function toggleRewindVisibility(entry: RewindEntry) {
  busy.value = true
  try {
    if (entry.is_public) await rewindApi.setPrivate(entry.year)
    else await rewindApi.setPublic(entry.year)
    notice.ok(t('tools.noticeRewindUpdated'))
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
    <PageHeader :title="t('tools.title')" :description="t('tools.description')" />
    <AccountNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2]" />

    <div
      v-else-if="!hasNfc && !hasPurchases && !hasRewind && !hasIpCheck"
      class="rounded-card bg-base-200/50"
    >
      <EmptyState :icon="Tools16" :title="t('tools.title')" />
    </div>

    <div v-else class="space-y-6">
      <ConsolePanel v-if="hasNfc" :icon="Wallet16" :title="t('tools.nfcTitle')">
        <form class="mb-4 flex flex-wrap items-end gap-3" @submit.prevent="claimNfc">
          <TextField
            id="nfc-uid"
            v-model="claimUid"
            root-class="min-w-[180px] flex-1"
            :label="t('tools.nfcUid')"
            control-class="font-mono"
          />
          <TextField
            id="nfc-label"
            v-model="claimLabel"
            root-class="min-w-[180px] flex-1"
            :label="t('tools.nfcLabel')"
          />
          <button
            type="submit"
            class="btn btn-primary btn-field"
            :disabled="busy || !claimUid.trim()"
          >
            {{ t('tools.claimNfc') }}
          </button>
        </form>
        <div v-if="nfcTags.length" class="space-y-2">
          <div v-for="tag in nfcTags" :key="tag.id" class="row-tile">
            <span class="icon-tile">
              <Wallet16 aria-hidden="true" />
            </span>
            <div class="min-w-0 flex-1">
              <p class="text-xs font-medium text-base-content">
                {{ tag.label || tag.name || tag.uid || tag.id }}
              </p>
              <p class="font-mono text-2xs text-faint">{{ tag.uid || tag.tag_uid || tag.id }}</p>
            </div>
            <div class="flex items-center gap-1.5">
              <button
                v-if="!tag.is_locked && !tag.locked"
                type="button"
                class="btn btn-outline btn-xs"
                :disabled="busy"
                @click="lockNfc(tag.id)"
              >
                {{ t('tools.lockNfc') }}
              </button>
              <button
                type="button"
                class="btn btn-ghost btn-xs text-error"
                :disabled="busy"
                @click="deleteNfc(tag.id)"
              >
                {{ t('common.delete') }}
              </button>
            </div>
          </div>
        </div>
        <EmptyState
          v-else
          :icon="Wallet16"
          :title="t('tools.nfcTitle')"
          :body="t('tools.noNfcTags')"
        />
      </ConsolePanel>

      <ConsolePanel v-if="hasPurchases" :icon="Receipt16" :title="t('tools.purchasesTitle')">
        <div class="space-y-4">
          <div>
            <div class="mb-2 flex items-center justify-between">
              <p class="text-xs font-medium text-base-content">{{ t('tools.affiliations') }}</p>
              <button
                type="button"
                class="btn btn-outline btn-xs"
                :disabled="busy"
                @click="createAffiliation"
              >
                {{ t('tools.createInvite') }}
              </button>
            </div>
            <div v-if="affiliations.length" class="space-y-2">
              <div v-for="aff in affiliations" :key="aff.id" class="row-tile">
                <span class="icon-tile">
                  <Receipt16 aria-hidden="true" />
                </span>
                <div class="flex min-w-0 flex-1 items-center gap-2">
                  <span class="font-mono text-xs text-base-content">{{ aff.spell }}</span>
                  <CopyButton :value="aff.spell" />
                </div>
                <button
                  type="button"
                  class="btn btn-ghost btn-xs text-error"
                  :disabled="busy"
                  @click="deleteAffiliation(aff.id)"
                >
                  {{ t('common.delete') }}
                </button>
              </div>
            </div>
            <EmptyState
              v-else
              :icon="Receipt16"
              :title="t('tools.affiliations')"
              :body="t('tools.noAffiliations')"
            />
          </div>

          <div class="pt-2">
            <p class="mb-2 text-xs font-medium text-base-content">
              {{ t('tools.nameChangeCard') }}
              <span v-if="nameChangeCard" class="ml-2 font-mono text-2xs text-faint">
                ({{ nameChangeCard.available ?? nameChangeCard.count ?? 0 }})
              </span>
            </p>
            <form class="flex flex-wrap items-end gap-3" @submit.prevent="useNameChangeCard">
              <TextField
                id="new-account-name"
                v-model="newAccountName"
                root-class="min-w-[220px] flex-1"
                :label="t('tools.newUsername')"
                control-class="font-mono"
              />
              <button
                type="submit"
                class="btn btn-outline btn-field"
                :disabled="busy || !newAccountName.trim()"
              >
                {{ t('tools.applyNameChange') }}
              </button>
            </form>
          </div>
        </div>
      </ConsolePanel>

      <ConsolePanel v-if="hasRewind" :icon="Time16" :title="t('tools.rewindTitle')">
        <div v-if="rewinds.length" class="space-y-2">
          <div v-for="item in rewinds" :key="item.year" class="row-tile">
            <span class="icon-tile">
              <Time16 aria-hidden="true" />
            </span>
            <div class="min-w-0 flex-1 text-xs">
              <span class="font-mono font-medium text-base-content">{{ item.year }}</span>
              <span v-if="item.code" class="ml-2 font-mono text-2xs text-faint">{{ item.code }}</span>
            </div>
            <button
              type="button"
              class="btn btn-outline btn-xs"
              :disabled="busy"
              @click="toggleRewindVisibility(item)"
            >
              {{ item.is_public ? t('tools.makePrivate') : t('tools.makePublic') }}
            </button>
          </div>
        </div>
        <EmptyState
          v-else
          :icon="Time16"
          :title="t('tools.rewindTitle')"
          :body="t('tools.noRewind')"
        />
      </ConsolePanel>

      <ConsolePanel v-if="hasIpCheck && ipInfo" :icon="Earth16" :title="t('tools.ipCheckTitle')">
        <dl class="grid gap-x-6 gap-y-2 text-xs sm:grid-cols-2">
          <div class="flex justify-between">
            <dt class="text-faint">Client IP</dt>
            <dd class="font-mono text-base-content">{{ ipInfo.client_ip || ipInfo.remote_ip || '—' }}</dd>
          </div>
          <div v-if="ipInfo.geo" class="flex justify-between">
            <dt class="text-faint">{{ t('tools.location') }}</dt>
            <dd class="text-dim">
              {{ [ipInfo.geo.city, ipInfo.geo.country].filter(Boolean).join(', ') || '—' }}
            </dd>
          </div>
          <div v-if="ipInfo.geo?.time_zone" class="flex justify-between">
            <dt class="text-faint">{{ t('tools.timeZone') }}</dt>
            <dd class="font-mono text-dim">{{ ipInfo.geo.time_zone }}</dd>
          </div>
        </dl>
      </ConsolePanel>
    </div>
  </div>
</template>
