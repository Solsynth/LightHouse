<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import QRCode from 'qrcode'
import {
  Add16,
  Checkmark16,
  Email16,
  FingerprintRecognition16,
  Password16,
  Power16,
  QrCode16,
  Security16,
  TrashCan16,
} from '@carbon/icons-vue'

import { useNoticeStore } from '@/stores/notice'
import { securityApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { AuthFactor } from '@/lib/api/types'
import { factorTypeDescription, factorTypeLabel } from '@/lib/enums'
import { relative, remaining } from '@/lib/format'
import PageHeader from '@/components/PageHeader.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import ConfirmAction from '@/components/ConfirmAction.vue'
import CopyButton from '@/components/CopyButton.vue'
import IconButton from '@/components/IconButton.vue'
import OneTimeCodeField from '@/components/OneTimeCodeField.vue'
import SecurityNav from '@/components/SecurityNav.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const factors = ref<AuthFactor[]>([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const pendingDelete = ref<AuthFactor | null>(null)

const factorOptions = computed(() => [
  { type: 5, label: factorTypeLabel(5), note: t('factors.recoveryNote') },
  { type: 3, label: factorTypeLabel(3), note: t('factors.authenticatorNote') },
  { type: 0, label: factorTypeLabel(0), note: t('factors.passwordNote') },
  { type: 1, label: factorTypeLabel(1), note: t('factors.emailCodeNote') },
  { type: 7, label: factorTypeLabel(7), note: t('factors.passkeyNote') },
  { type: 4, label: factorTypeLabel(4), note: t('factors.pinNote') },
])

// The API rejects a second factor of the same type; do not offer one.
const addable = computed(() =>
  factorOptions.value.filter(
    (option) => !factors.value.some((factor) => factor.type === option.type),
  ),
)

const chosenType = ref(3)
const secret = ref('')
const created = ref<AuthFactor | null>(null)
const totpQr = ref('')
const totpCode = ref('')
const totpError = ref('')
const pendingVerify = ref<AuthFactor | null>(null)
const modalCode = ref('')
const modalError = ref('')

const hasRecovery = computed(() => factors.value.some((f) => f.type === 5))

/**
 * The change-password form needs a live, enabled password factor; the server
 * refuses without one and the "Add a Factor" panel is the place to create it.
 */
const passwordFactor = computed(() =>
  factors.value.find((f) => f.type === 0 && f.enabled_at && !f.deleted_at),
)
const currentPassword = ref('')
const nextPassword = ref('')
const confirmPassword = ref('')

const nextPasswordProblem = computed(() => {
  if (!nextPassword.value) return ''
  if (nextPassword.value.length < 4) return t('factors.passwordTooShort')
  if (nextPassword.value.length > 128) return t('factors.passwordTooLong')
  if (confirmPassword.value && confirmPassword.value !== nextPassword.value) {
    return t('factors.passwordMismatch')
  }
  return ''
})

const canChangePassword = computed(
  () =>
    Boolean(passwordFactor.value) &&
    currentPassword.value.length > 0 &&
    nextPassword.value.length >= 4 &&
    nextPassword.value.length <= 128 &&
    confirmPassword.value === nextPassword.value &&
    !busy.value,
)

async function changePassword() {
  if (!canChangePassword.value) return
  busy.value = true
  try {
    await securityApi.changePassword(currentPassword.value, nextPassword.value)
    currentPassword.value = ''
    nextPassword.value = ''
    confirmPassword.value = ''
    notice.ok(t('factors.noticePasswordChanged'))
  } catch (caught) {
    notice.fail(caught instanceof StargateError ? caught.message : t('factors.errorPasswordChange'))
  } finally {
    busy.value = false
  }
}

watch(addable, (options) => {
  if (!options.some((option) => option.type === chosenType.value)) {
    chosenType.value = options[0]?.type ?? 0
  }
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    factors.value = await securityApi.factors()
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('factors.errorLoad')
  } finally {
    loading.value = false
  }
}

function clearCreated() {
  created.value = null
  totpQr.value = ''
  totpCode.value = ''
  totpError.value = ''
}

async function renderTotpQr(uri: unknown) {
  if (typeof uri !== 'string' || !uri) {
    totpQr.value = ''
    return
  }
  try {
    totpQr.value = await QRCode.toDataURL(uri, {
      margin: 1,
      width: 180,
      errorCorrectionLevel: 'M',
      color: { dark: '#171618', light: '#ffffff' },
    })
  } catch {
    totpQr.value = ''
  }
}

async function create() {
  busy.value = true
  try {
    const factor = await securityApi.createFactor(chosenType.value, secret.value || undefined)
    created.value = factor
    secret.value = ''
    totpCode.value = ''
    totpError.value = ''
    await renderTotpQr(factor.created_response?.uri)
    notice.ok(t('factors.noticeAdded', { factor: factorTypeLabel(factor.type) }))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof StargateError ? caught.message : t('factors.errorAdd'))
  } finally {
    busy.value = false
  }
}

async function verifyCreatedTotp() {
  const factor = created.value
  if (!factor || totpCode.value.length !== 6) return
  busy.value = true
  totpError.value = ''
  try {
    await securityApi.enableFactor(factor.id, totpCode.value)
    clearCreated()
    notice.ok(t('factors.noticeEnabled', { factor: factorTypeLabel(factor.type) }))
    await load()
  } catch (caught) {
    totpError.value = caught instanceof StargateError ? caught.message : t('factors.errorVerify')
  } finally {
    busy.value = false
  }
}

async function toggle(factor: AuthFactor) {
  if (!factor.enabled_at && factor.type === 3) {
    pendingVerify.value = factor
    modalCode.value = ''
    modalError.value = ''
    return
  }
  busy.value = true
  try {
    if (factor.enabled_at) {
      await securityApi.disableFactor(factor.id)
      notice.ok(t('factors.noticeDisabled', { factor: factorTypeLabel(factor.type) }))
    } else {
      await securityApi.enableFactor(factor.id)
      notice.ok(t('factors.noticeEnabled', { factor: factorTypeLabel(factor.type) }))
    }
    await load()
  } catch (caught) {
    notice.fail(caught instanceof StargateError ? caught.message : t('factors.errorUpdate'))
  } finally {
    busy.value = false
  }
}

async function verifyModalTotp() {
  const factor = pendingVerify.value
  if (!factor || modalCode.value.length !== 6) return
  busy.value = true
  modalError.value = ''
  try {
    await securityApi.enableFactor(factor.id, modalCode.value)
    if (created.value?.id === factor.id) clearCreated()
    pendingVerify.value = null
    modalCode.value = ''
    notice.ok(t('factors.noticeEnabled', { factor: factorTypeLabel(factor.type) }))
    await load()
  } catch (caught) {
    modalError.value = caught instanceof StargateError ? caught.message : t('factors.errorVerify')
  } finally {
    busy.value = false
  }
}

async function remove() {
  const target = pendingDelete.value
  if (!target) return
  busy.value = true
  try {
    await securityApi.deleteFactor(target.id)
    if (created.value?.id === target.id) clearCreated()
    notice.ok(t('factors.noticeDeleted', { factor: factorTypeLabel(target.type) }))
    pendingDelete.value = null
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('factors.errorDelete'))
  } finally {
    busy.value = false
  }
}

function createdSecret(): string {
  const response = created.value?.created_response
  if (!response) return ''
  const code = response.recovery_code ?? response.secret
  return typeof code === 'string' ? code : ''
}

/** The glyph that names a factor's kind in the list row. */
function factorIcon(type: number) {
  switch (type) {
    case 3:
      return QrCode16
    case 1:
      return Email16
    case 7:
      return FingerprintRecognition16
    case 5:
    case 4:
    case 0:
      return Password16
    default:
      return Security16
  }
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader :title="t('factors.title')" :description="t('factors.description')" />

    <SecurityNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>

    <div class="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_320px]">
      <ConsolePanel
        :icon="Security16"
        :title="t('factors.configured')"
        :note="loading ? undefined : t('factors.totalNote', { n: factors.length })"
      >
        <LoadingSkeleton v-if="loading" variant="rows" :rows="4" />

        <EmptyState
          v-else-if="!factors.length"
          :icon="Security16"
          :title="t('factors.configured')"
          :body="t('factors.empty')"
        />

        <ul v-else class="space-y-2">
          <li v-for="factor in factors" :key="factor.id" class="row-tile items-start">
            <span class="icon-tile" aria-hidden="true">
              <component :is="factorIcon(factor.type)" />
            </span>
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-xs text-base-content">
                  {{ factorTypeLabel(factor.type) }}
                </span>
                <span class="chip" :class="factor.enabled_at ? 'text-success' : 'text-warning'">
                  {{ factor.enabled_at ? t('common.enabled') : t('common.disabled') }}
                </span>
                <span class="chip">{{ t('factors.weight', { n: factor.trustworthy }) }}</span>
              </div>
              <p class="mt-1 max-w-md voice text-[12px] text-faint">
                {{ factorTypeDescription(factor.type) }}
              </p>
              <p class="mt-1 text-2xs text-faint">
                {{ t('factors.added', { time: relative(factor.created_at) }) }}
                <template v-if="factor.enabled_at">
                  · {{ t('factors.enabledAt', { time: relative(factor.enabled_at) }) }}
                </template>
                <template v-if="factor.expired_at"> · {{ remaining(factor.expired_at) }} </template>
              </p>
            </div>
            <div class="flex shrink-0 items-center gap-1">
              <IconButton
                :label="factor.enabled_at ? t('factors.disable') : t('factors.enable')"
                :disabled="busy"
                @click="toggle(factor)"
              >
                <Power16 aria-hidden="true" />
              </IconButton>
              <IconButton
                :label="t('common.delete')"
                tone="danger"
                :disabled="busy"
                @click="pendingDelete = factor"
              >
                <TrashCan16 aria-hidden="true" />
              </IconButton>
            </div>
          </li>
        </ul>
      </ConsolePanel>

      <div class="space-y-6">
        <ConsolePanel :icon="Add16" :title="t('factors.addFactor')">
          <p v-if="!hasRecovery" class="note note-warning mb-4 leading-relaxed text-2xs">
            {{ t('factors.recoveryFirst') }}
          </p>

          <template v-if="addable.length">
            <TextField
              id="factor-type"
              v-model.number="chosenType"
              as="select"
              :label="t('factors.factor')"
              :hint="addable.find((item) => item.type === chosenType)?.note"
            >
              <option v-for="option in addable" :key="option.type" :value="option.type">
                {{ option.label }}
              </option>
            </TextField>

            <TextField
              v-if="chosenType === 0 || chosenType === 4"
              id="factor-secret"
              v-model="secret"
              root-class="mt-4"
              :label="t('factors.secret')"
              type="password"
              autocomplete="new-password"
            />

            <button
              type="button"
              class="btn btn-primary btn-sm mt-4 w-full"
              :disabled="busy"
              @click="create"
            >
              {{ busy ? t('factors.adding') : t('factors.addAction') }}
            </button>
          </template>

          <p v-else class="voice text-[12px]">
            {{ t('factors.allConfigured') }}
          </p>

          <div v-if="created && createdSecret()" class="mt-4 rounded-chip bg-warning/12 p-3.5">
            <div class="flex items-center justify-between gap-2">
              <p class="text-2xs uppercase tracking-[0.12em] text-warning">
                {{
                  created.type === 5 ? t('factors.recoveryCode') : t('factors.authenticatorSecret')
                }}
              </p>
              <CopyButton
                :value="createdSecret()"
                :label="
                  created.type === 5 ? t('factors.recoveryCode') : t('factors.authenticatorSecret')
                "
              />
            </div>

            <div
              v-if="created.type === 3 && totpQr"
              class="mt-3 flex justify-center rounded-card bg-white p-3 shadow-sm"
            >
              <img :src="totpQr" class="h-[180px] w-[180px]" :alt="t('factors.qrAlt')" />
            </div>

            <p class="mt-2 break-all font-mono text-xs text-base-content">
              {{ createdSecret() }}
            </p>
            <p class="mt-2 voice text-[12px] text-faint">
              {{ t('factors.shownOnce') }}
            </p>

            <form
              v-if="created.type === 3"
              class="mt-4 border-t border-base-content/10 pt-3"
              @submit.prevent="verifyCreatedTotp"
            >
              <OneTimeCodeField
                v-model="totpCode"
                :label="t('factors.verifyCodeLabel')"
                :disabled="busy"
                :invalid="Boolean(totpError)"
                :hint="totpError || t('factors.verifyCodeHint')"
                autofocus
              />
              <button
                type="submit"
                class="btn btn-primary btn-sm mt-3 w-full"
                :disabled="busy || totpCode.length !== 6"
              >
                {{ busy ? t('factors.verifying') : t('factors.verifyAction') }}
              </button>
            </form>
          </div>
        </ConsolePanel>

        <ConsolePanel v-if="passwordFactor" :icon="Password16" :title="t('factors.changePassword')">
          <p class="voice text-[12px]">
            {{ t('factors.changePasswordBody') }}
          </p>

          <TextField
            id="password-current"
            v-model="currentPassword"
            root-class="mt-4"
            :label="t('factors.currentPassword')"
            type="password"
            autocomplete="current-password"
          />

          <TextField
            id="password-next"
            v-model="nextPassword"
            root-class="mt-4"
            :label="t('factors.newPassword')"
            type="password"
            autocomplete="new-password"
            :invalid="Boolean(nextPasswordProblem)"
            :hint="nextPasswordProblem"
          />

          <TextField
            id="password-confirm"
            v-model="confirmPassword"
            root-class="mt-4"
            :label="t('factors.confirmPassword')"
            type="password"
            autocomplete="new-password"
          />

          <button
            type="button"
            class="btn btn-primary btn-sm mt-4 w-full"
            :disabled="!canChangePassword"
            @click="changePassword"
          >
            {{ busy ? t('factors.changingPassword') : t('factors.changePasswordAction') }}
          </button>
        </ConsolePanel>

        <ConsolePanel :icon="Checkmark16" :title="t('factors.howSteps')">
          <p class="voice text-[12px]">
            {{ t('factors.howStepsBody') }}
          </p>
          <RouterLink to="/security/preferences" class="mt-3 inline-block text-2xs link-quiet">
            {{ t('factors.changeMode') }}
          </RouterLink>
        </ConsolePanel>
      </div>
    </div>

    <ConfirmAction
      v-if="pendingDelete"
      :title="t('factors.deleteTitle')"
      :body="t('factors.deleteBody', { factor: factorTypeLabel(pendingDelete.type) })"
      :action="t('factors.deleteAction')"
      tone="error"
      :busy="busy"
      @cancel="pendingDelete = null"
      @confirm="remove"
    />

    <dialog
      v-if="pendingVerify"
      class="modal modal-open"
      aria-modal="true"
      :aria-label="t('factors.verifyTitle')"
    >
      <form class="modal-box max-w-sm overflow-hidden p-0" @submit.prevent="verifyModalTotp">
        <div class="px-6 py-5">
          <h2 class="text-sm text-base-content">{{ t('factors.verifyTitle') }}</h2>
          <p class="voice mt-2">{{ t('factors.verifyBody') }}</p>
          <OneTimeCodeField
            v-model="modalCode"
            root-class="mt-4"
            :label="t('factors.verifyCodeLabel')"
            :disabled="busy"
            :invalid="Boolean(modalError)"
            :hint="modalError || t('factors.verifyCodeHint')"
            autofocus
          />
        </div>
        <footer class="flex items-center justify-end gap-2 bg-base-200/50 px-5 py-3">
          <button
            type="button"
            class="btn btn-ghost btn-xs"
            :disabled="busy"
            @click="pendingVerify = null"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="submit"
            class="btn btn-primary btn-xs"
            :disabled="busy || modalCode.length !== 6"
          >
            {{ busy ? t('factors.verifying') : t('factors.verifyAction') }}
          </button>
        </footer>
      </form>
      <button
        type="button"
        class="modal-backdrop bg-black/60"
        :aria-label="t('common.cancel')"
        @click="pendingVerify = null"
      />
    </dialog>
  </div>
</template>
