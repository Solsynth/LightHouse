<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  Checkmark16,
  Download16,
  Earth16,
  Launch16,
  View16,
  ViewOff16,
} from '@carbon/icons-vue'

import { useModulesStore } from '@/stores/modules'
import { useNoticeStore } from '@/stores/notice'
import { useSessionStore } from '@/stores/session'
import { MODULES } from '@/lib/modules'
import { deviceIdentity } from '@/lib/device'
import {
  handoffTargetUrl,
  landingQuery,
  requestedLanding,
  resolveLanding,
  type Landing,
} from '@/lib/signInTarget'
import { canRegisterWithProvider, providerLabel } from '@/lib/providers'
import { authApi, signInApi } from '@/lib/api'
import { buildUrl, StargateError } from '@/lib/api/client'
import CaptchaWidget from '@/components/CaptchaWidget.vue'
import ConfuseSpinner from '@/components/ConfuseSpinner.vue'
import ProviderMark from '@/components/ProviderMark.vue'
import TextField from '@/components/TextField.vue'
import type { CaptchaConfig } from '@/lib/api/types'

const { t, locale } = useI18n()
const router = useRouter()
const route = useRoute()
const notice = useNoticeStore()
const modules = useModulesStore()
const session = useSessionStore()

const WEB_APP_URL = 'https://web.solian.app'
const DOWNLOAD_APP_URL = 'https://solsynth.dev/products/solar-network'

const step = ref<'email' | 'details' | 'done'>('email')
const showPassword = ref(false)
const showInviteCode = ref(false)
const leaving = ref(false)
const checkingEmail = ref(false)
const nameField = ref<InstanceType<typeof TextField> | null>(null)
const emailField = ref<InstanceType<typeof TextField> | null>(null)
const inviteField = ref<InstanceType<typeof TextField> | null>(null)
const captchaWidget = ref<InstanceType<typeof CaptchaWidget> | null>(null)

const createdAccount = ref<{ name: string; email: string } | null>(null)

const form = ref({
  email: '',
  affiliationSpell: '',
  name: '',
  password: '',
})
const captcha = ref<CaptchaConfig | null>(null)
const captchaToken = ref('')
const busy = ref(false)
const fieldErrors = ref<Record<string, string[]>>({})
const submitError = ref('')
const providers = ref<string[]>([])

const landing = ref<Landing | null>(null)
const landingRequested = requestedLanding(route.query)
const landingPending = ref(landingRequested !== '')

const landingResolved = resolveLanding(landingRequested).then((resolved) => {
  landing.value = resolved
  landingPending.value = false
  if (landingRequested && resolved === null) notice.fail(t('signIn.errorRedirectRefused'))
  return resolved ?? { target: '/account', kind: 'page' as const }
})

const providerReturnUrl = computed(() => landing.value?.target ?? '/account')
const socialServed = computed(() => modules.hasAll([MODULES.social]))

// Promote Google and GitHub to primary full-width buttons when configured;
// additional OIDC providers sit in a compact mark row underneath.
const PRIMARY_ORDER = ['google', 'github']
const sortedProviders = computed(() => {
  const list = [...providers.value]
  list.sort((a, b) => {
    const ai = PRIMARY_ORDER.indexOf(a.toLowerCase())
    const bi = PRIMARY_ORDER.indexOf(b.toLowerCase())
    if (ai !== -1 && bi !== -1) return ai - bi
    if (ai !== -1) return -1
    if (bi !== -1) return 1
    return 0
  })
  return list
})

const primaryProviders = computed(() => sortedProviders.value.slice(0, 2))
const secondaryProviders = computed(() => sortedProviders.value.slice(2))

function providerUrl(provider: string): string {
  return buildUrl(`/auth/login/${encodeURIComponent(provider)}`, {
    flow: 'login',
    returnUrl: providerReturnUrl.value,
    deviceId: deviceIdentity().id,
  })
}

async function loadProviders() {
  if (!socialServed.value) {
    providers.value = []
    return
  }
  try {
    const all = await authApi.providers()
    providers.value = all.filter(canRegisterWithProvider)
  } catch {
    providers.value = []
  }
}

async function leaveIfSignedIn() {
  if (!session.signedIn || !landingRequested) return
  leaving.value = true
  const resolved = await landingResolved
  if (resolved.kind === 'page') {
    await router.replace(resolved.target)
    return
  }
  if (resolved.kind === 'shared') {
    window.location.assign(resolved.target)
    return
  }
  try {
    window.location.assign(await handoffTargetUrl(resolved.target))
  } catch {
    leaving.value = false
  }
}

const emailProblem = computed(() => {
  const value = form.value.email.trim()
  if (!value) return ''
  if (value.includes('+')) return t('createAccount.emailPlusProblem')
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value)) return t('createAccount.emailInvalidProblem')
  return ''
})

const hasAffiliationSpell = computed(() => form.value.affiliationSpell.trim().length > 0)

const emailValid = computed(() => {
  const hasEmail = form.value.email.trim().length > 0
  if (hasEmail) return !emailProblem.value
  return hasAffiliationSpell.value
})

const nameProblem = computed(() => {
  const value = form.value.name
  if (!value) return ''
  if (!/^[A-Za-z0-9_-]{2,256}$/.test(value)) {
    return t('createAccount.usernameProblem')
  }
  return ''
})

const passwordProblem = computed(() => {
  const value = form.value.password
  if (!value) return ''
  if (value.length < 4) return t('createAccount.passwordTooShort')
  if (value.length > 128) return t('createAccount.passwordTooLong')
  return ''
})

const passwordStrength = computed<0 | 1 | 2 | 3>(() => {
  const v = form.value.password
  if (!v) return 0
  if (v.length < 8) return 1
  let score = 1
  if (v.length >= 12) score += 1
  const classes = [/[a-z]/, /[A-Z]/, /\d/, /[^A-Za-z0-9]/].filter((re) => re.test(v)).length
  if (classes >= 2) score += 1
  return Math.min(3, score) as 1 | 2 | 3
})

const passwordStrengthLabel = computed(() => {
  if (passwordStrength.value === 1) return t('createAccount.passwordWeak')
  if (passwordStrength.value === 2) return t('createAccount.passwordFair')
  if (passwordStrength.value === 3) return t('createAccount.passwordStrong')
  return ''
})

const usernameHint = computed(() => {
  if (nameProblem.value) return nameProblem.value
  if (fieldErrors.value.name?.[0]) return fieldErrors.value.name[0]
  const trimmed = form.value.name.trim()
  if (trimmed.length >= 2) return t('createAccount.usernamePreview', { name: trimmed })
  return ''
})

const signInAfterCreateTo = computed(() => ({
  name: 'sign-in',
  query: {
    ...landingQuery(route.query),
    ...(createdAccount.value?.name ? { account: createdAccount.value.name } : {}),
  },
}))

const captchaError = computed(() => fieldErrors.value.captcha_token?.[0] ?? '')

const valid = computed(
  () =>
    emailValid.value &&
    form.value.name.length > 1 &&
    form.value.password.length >= 4 &&
    !nameProblem.value &&
    !passwordProblem.value,
)

/** Extract the most specific human-readable reason from an API error. */
function extractFailureReason(caught: unknown): string {
  if (caught instanceof StargateError) {
    if (caught.detail?.trim()) return caught.detail.trim()
    if (caught.fields) {
      for (const messages of Object.values(caught.fields)) {
        if (messages[0]?.trim()) return messages[0].trim()
      }
    }
    if (caught.message?.trim()) return caught.message.trim()
  }
  if (caught instanceof Error && caught.message.trim()) return caught.message.trim()
  return t('createAccount.errorCreateFailed')
}

/** Derive a clean default username from the email prefix so users type less. */
function suggestUsername(email: string): string {
  const prefix = email.split('@')[0] ?? ''
  const cleaned = prefix.replace(/[^A-Za-z0-9_-]/g, '')
  return cleaned.length >= 2 ? cleaned.slice(0, 32) : ''
}

async function continueWithEmail() {
  if (!emailValid.value || checkingEmail.value) return
  fieldErrors.value = {}
  submitError.value = ''
  checkingEmail.value = true
  const email = form.value.email.trim()
  const affiliationSpell = form.value.affiliationSpell.trim()
  try {
    await signInApi.validateRegistration({
      ...(email ? { email } : {}),
      ...(affiliationSpell ? { affiliation_spell: affiliationSpell } : {}),
    })
  } catch (caught) {
    if (caught instanceof StargateError && caught.status >= 400 && caught.status < 500) {
      const reason = extractFailureReason(caught)
      if (caught.code === 'PASSPORT_AFFILIATION_INVITE_INVALID') {
        fieldErrors.value = { affiliation_spell: [reason] }
      } else {
        fieldErrors.value = { email: [reason] }
      }
      notice.fail(reason)
      checkingEmail.value = false
      return
    }
    // Transient network/server errors don't block advancing — POST /accounts validates again.
  } finally {
    checkingEmail.value = false
  }

  if (!form.value.name && email) {
    form.value.name = suggestUsername(email)
  }
  step.value = 'details'
  await nextTick()
  nameField.value?.focus()
}

async function editEmail() {
  submitError.value = ''
  step.value = 'email'
  await nextTick()
  emailField.value?.focus()
}

async function revealInviteCode() {
  showInviteCode.value = true
  await nextTick()
  inviteField.value?.focus()
}

function onCaptchaVerified(token: string) {
  captchaToken.value = token
  if (fieldErrors.value.captcha_token) {
    const rest = { ...fieldErrors.value }
    delete rest.captcha_token
    fieldErrors.value = rest
  }
  if (submitError.value === t('createAccount.captchaRequired')) {
    submitError.value = ''
  }
}

async function submit() {
  if (!valid.value || busy.value) return
  fieldErrors.value = {}
  submitError.value = ''

  if (captcha.value && !captchaToken.value) {
    const reason = t('createAccount.captchaRequired')
    fieldErrors.value = { captcha_token: [reason] }
    submitError.value = reason
    notice.fail(reason)
    return
  }

  busy.value = true
  try {
    const name = form.value.name.trim()
    const email = form.value.email.trim()
    const affiliationSpell = form.value.affiliationSpell.trim()
    const language = locale.value.toLowerCase().startsWith('zh') ? 'zh-cn' : 'en-us'
    await signInApi.register({
      name,
      nick: name,
      ...(email ? { email } : {}),
      ...(affiliationSpell ? { affiliation_spell: affiliationSpell } : {}),
      password: form.value.password,
      language,
      captcha_token: captchaToken.value,
    })
    createdAccount.value = { name, email }
    notice.ok(t('createAccount.noticeCreated'))
    step.value = 'done'
  } catch (caught) {
    const reason = extractFailureReason(caught)
    submitError.value = reason

    if (caught instanceof StargateError) {
      const nextFields: Record<string, string[]> = { ...caught.fields }
      const lowerDetail = (caught.detail ?? '').toLowerCase()
      if (
        caught.code === 'PADLOCK_ACCOUNT_NAME_TAKEN' ||
        lowerDetail.includes('account name')
      ) {
        nextFields.name = [reason]
      } else if (
        caught.code === 'PADLOCK_ACCOUNT_EMAIL_TAKEN' ||
        lowerDetail.includes('email')
      ) {
        nextFields.email = [reason]
      } else if (caught.code === 'PASSPORT_AFFILIATION_INVITE_INVALID') {
        nextFields.affiliation_spell = [reason]
      }
      fieldErrors.value = nextFields

      if (
        (nextFields.email || nextFields.affiliation_spell) &&
        !nextFields.name &&
        !nextFields.password
      ) {
        if (nextFields.affiliation_spell) showInviteCode.value = true
        step.value = 'email'
      }
    }

    // Captcha tokens are single-use; reset so the user can retry without reloading.
    if (captcha.value) {
      captchaToken.value = ''
      captchaWidget.value?.reset()
    }

    notice.fail(reason)
  } finally {
    busy.value = false
  }
}

onMounted(async () => {
  const queryInvite =
    (typeof route.query.invite === 'string' && route.query.invite.trim()) ||
    (typeof route.query.spell === 'string' && route.query.spell.trim()) ||
    (typeof route.query.affiliation_spell === 'string' && route.query.affiliation_spell.trim()) ||
    ''
  if (queryInvite) {
    form.value.affiliationSpell = queryInvite
    showInviteCode.value = true
  }
  if (typeof route.query.captcha_tk === 'string') {
    captchaToken.value = route.query.captcha_tk
    await router.replace({ name: 'create-account', query: landingQuery(route.query) })
  }
  void leaveIfSignedIn()
  void loadProviders()
  try {
    captcha.value = await authApi.captchaConfig()
  } catch {
    captcha.value = null
  }
})
</script>

<template>
  <div>
    <div v-if="step !== 'done'" class="mb-7">
      <div class="mb-3 flex items-center gap-2" aria-hidden="true">
        <span class="h-1 flex-1 rounded-full bg-primary transition-colors" />
        <span
          class="h-1 flex-1 rounded-full transition-colors"
          :class="step === 'details' ? 'bg-primary' : 'bg-base-300'"
        />
        <span class="ml-1 font-mono text-2xs text-faint">
          {{ t('createAccount.stepOf', { current: step === 'details' ? 2 : 1, total: 2 }) }}
        </span>
      </div>
      <h1 class="title text-2xl text-base-content">
        {{ step === 'details' ? t('createAccount.finishTitle') : t('createAccount.title') }}
      </h1>
      <p class="voice mt-2">
        {{ step === 'details' ? t('createAccount.finishIntro') : t('createAccount.intro') }}
      </p>
    </div>

    <div
      v-if="leaving"
      class="flex flex-col items-center py-12 text-center"
      role="status"
      aria-live="polite"
    >
      <ConfuseSpinner text="0.o o.0" class="text-primary" />
      <p class="voice mt-3">{{ t('signIn.handingOff') }}</p>
    </div>

    <Transition v-else name="step" mode="out-in">
      <!-- Step 1: One-click OIDC or email entry -->
      <div v-if="step === 'email'" key="email">
        <div v-if="sortedProviders.length" class="space-y-2">
          <a
            v-for="provider in primaryProviders"
            :key="provider"
            :href="landingPending ? undefined : providerUrl(provider)"
            class="btn btn-outline w-full justify-center gap-2.5 text-base-content"
            :class="{ 'pointer-events-none opacity-50': landingPending }"
            :aria-disabled="landingPending"
          >
            <ProviderMark :provider="provider" />
            <span>{{ t('createAccount.continueWith', { provider: providerLabel(provider) }) }}</span>
          </a>

          <div
            v-if="secondaryProviders.length"
            class="flex flex-wrap items-center justify-center gap-2 pt-1"
          >
            <a
              v-for="provider in secondaryProviders"
              :key="provider"
              :href="landingPending ? undefined : providerUrl(provider)"
              class="btn btn-outline btn-square size-10 text-base-content"
              :class="{ 'pointer-events-none opacity-50': landingPending }"
              :aria-disabled="landingPending"
              :title="providerLabel(provider)"
              :aria-label="t('createAccount.continueWith', { provider: providerLabel(provider) })"
            >
              <ProviderMark :provider="provider" />
            </a>
          </div>

          <div class="flex items-center gap-3 py-4">
            <div class="h-px flex-1 bg-line-soft" />
            <span class="text-2xs text-faint">{{ t('createAccount.orWithEmail') }}</span>
            <div class="h-px flex-1 bg-line-soft" />
          </div>
        </div>

        <form class="space-y-3.5" @submit.prevent="continueWithEmail">
          <TextField
            id="email"
            ref="emailField"
            v-model="form.email"
            :label="hasAffiliationSpell ? t('createAccount.emailOptional') : t('createAccount.email')"
            size="md"
            type="email"
            autocomplete="email"
            autocapitalize="off"
            spellcheck="false"
            :disabled="busy || checkingEmail"
            :invalid="Boolean(emailProblem || fieldErrors.email)"
            :hint="emailProblem || fieldErrors.email?.[0]"
          />

          <div v-if="showInviteCode || hasAffiliationSpell">
            <TextField
              id="affiliation-spell"
              ref="inviteField"
              v-model="form.affiliationSpell"
              :label="t('createAccount.affiliationSpell')"
              size="md"
              autocomplete="off"
              autocapitalize="characters"
              spellcheck="false"
              :placeholder="t('createAccount.affiliationSpellPlaceholder')"
              :disabled="busy || checkingEmail"
              :invalid="Boolean(fieldErrors.affiliation_spell)"
              :hint="fieldErrors.affiliation_spell?.[0] || t('createAccount.affiliationSpellHint')"
            />
          </div>
          <div v-else class="flex justify-end">
            <button
              type="button"
              class="text-2xs text-dim transition-colors hover:text-base-content"
              :disabled="busy || checkingEmail"
              @click="revealInviteCode"
            >
              {{ t('createAccount.haveInviteCode') }}
            </button>
          </div>

          <button
            type="submit"
            class="btn btn-primary mt-4 w-full"
            :disabled="!emailValid || checkingEmail"
          >
            <ConfuseSpinner v-if="checkingEmail" inline text="0.o o.0" font-size="0.8125rem" />
            {{ checkingEmail ? t('signIn.checking') : t('common.continue') }}
          </button>
        </form>
      </div>

      <!-- Step 2: Username + password + verification -->
      <form v-else-if="step === 'details'" key="details" class="space-y-3.5" @submit.prevent="submit">
        <header
          class="flex items-center justify-between gap-3 rounded-chip bg-base-200/70 px-3.5 py-2"
        >
          <div class="min-w-0">
            <p class="truncate text-xs text-base-content">
              {{
                form.email.trim() ||
                t('createAccount.inviteCodeChip', { code: form.affiliationSpell.trim() })
              }}
            </p>
            <p
              v-if="form.email.trim() && hasAffiliationSpell"
              class="truncate font-mono text-2xs text-faint"
            >
              {{ t('createAccount.inviteCodeChip', { code: form.affiliationSpell.trim() }) }}
            </p>
          </div>
          <button
            type="button"
            class="shrink-0 text-2xs text-dim hover:text-base-content"
            :disabled="busy"
            @click="editEmail"
          >
            {{ t('createAccount.changeEmail') }}
          </button>
        </header>

        <TextField
          id="name"
          ref="nameField"
          v-model="form.name"
          :label="t('createAccount.username')"
          size="md"
          autocomplete="username"
          autocapitalize="off"
          spellcheck="false"
          placeholder="littlesheep"
          :disabled="busy"
          :invalid="Boolean(nameProblem || fieldErrors.name)"
          :hint="usernameHint"
        />

        <div>
          <TextField
            id="password"
            v-model="form.password"
            :label="t('createAccount.password')"
            size="md"
            :type="showPassword ? 'text' : 'password'"
            autocomplete="new-password"
            :disabled="busy"
            :invalid="Boolean(passwordProblem || fieldErrors.password)"
            :hint="passwordProblem || fieldErrors.password?.[0]"
          >
            <template #action>
              <button
                type="button"
                class="field-action"
                :aria-label="
                  showPassword ? t('createAccount.hidePassword') : t('createAccount.showPassword')
                "
                @click="showPassword = !showPassword"
              >
                <ViewOff16 v-if="showPassword" aria-hidden="true" />
                <View16 v-else aria-hidden="true" />
              </button>
            </template>
          </TextField>

          <div
            v-if="form.password.length > 0 && !passwordProblem && !fieldErrors.password"
            class="mt-2 space-y-1"
            aria-live="polite"
          >
            <div class="flex gap-1" aria-hidden="true">
              <span
                v-for="bar in 3"
                :key="bar"
                class="h-1 flex-1 rounded-full transition-colors"
                :class="
                  bar <= passwordStrength
                    ? passwordStrength === 1
                      ? 'bg-warning'
                      : passwordStrength === 2
                        ? 'bg-primary'
                        : 'bg-success'
                    : 'bg-base-300'
                "
              />
            </div>
            <p class="text-2xs text-faint">{{ passwordStrengthLabel }}</p>
          </div>
        </div>

        <div v-if="captcha" class="pt-1">
          <p class="field-label">{{ t('createAccount.verification') }}</p>
          <CaptchaWidget
            ref="captchaWidget"
            :provider="captcha.provider"
            :api-key="captcha.apiKey"
            :endpoint="captcha.endpoint"
            :script-url="captcha.scriptUrl"
            @verified="onCaptchaVerified"
          />
          <p v-if="captchaError" class="mt-1.5 text-2xs text-error">
            {{ captchaError }}
          </p>
        </div>

        <p
          v-if="submitError && !captchaError && !fieldErrors.name && !fieldErrors.password"
          class="note note-error"
        >
          {{ submitError }}
        </p>

        <button type="submit" class="btn btn-primary mt-2 w-full" :disabled="busy || !valid">
          <ConfuseSpinner v-if="busy" inline text="0.o o.0" font-size="0.8125rem" />
          {{ busy ? t('createAccount.creating') : t('createAccount.submit') }}
        </button>
      </form>

      <!-- Step 3: Account ready + Solar Network guide -->
      <div v-else key="done" class="space-y-5">
        <div class="space-y-2">
          <span
            class="inline-grid size-10 place-items-center rounded-chip bg-success/15 text-success"
            aria-hidden="true"
          >
            <Checkmark16 />
          </span>
          <h1 class="title pt-1 text-2xl text-base-content">
            {{ t('createAccount.doneTitle') }}
          </h1>
          <p class="voice">
            {{ t('createAccount.doneIntro', { name: createdAccount?.name ?? '' }) }}
          </p>
        </div>

        <p v-if="createdAccount?.email" class="note">
          {{ t('createAccount.verifyEmailNote', { email: createdAccount.email }) }}
        </p>

        <RouterLink :to="signInAfterCreateTo" class="btn btn-primary w-full">
          {{ landingRequested ? t('createAccount.signInToContinue') : t('createAccount.signInNow') }}
        </RouterLink>

        <section class="rounded-card bg-tint/70 p-4 space-y-3">
          <div>
            <h2 class="text-xs font-semibold text-base-content">
              {{ t('createAccount.guideTitle') }}
            </h2>
            <p class="mt-1 text-2xs leading-relaxed text-dim">
              {{ t('createAccount.guideBody') }}
            </p>
          </div>
          <div class="grid gap-2 sm:grid-cols-2">
            <a
              :href="WEB_APP_URL"
              target="_blank"
              rel="noopener noreferrer"
              class="btn btn-outline btn-sm justify-between gap-2 text-base-content"
            >
              <span class="inline-flex items-center gap-1.5 truncate">
                <Earth16 class="shrink-0 text-primary" aria-hidden="true" />
                <span class="truncate">{{ t('createAccount.openWebApp') }}</span>
              </span>
              <Launch16 class="shrink-0 text-faint" aria-hidden="true" />
            </a>
            <a
              :href="DOWNLOAD_APP_URL"
              target="_blank"
              rel="noopener noreferrer"
              class="btn btn-outline btn-sm justify-between gap-2 text-base-content"
            >
              <span class="inline-flex items-center gap-1.5 truncate">
                <Download16 class="shrink-0 text-primary" aria-hidden="true" />
                <span class="truncate">{{ t('createAccount.downloadApp') }}</span>
              </span>
              <Launch16 class="shrink-0 text-faint" aria-hidden="true" />
            </a>
          </div>
        </section>
      </div>
    </Transition>

    <p v-if="!leaving && step !== 'done'" class="voice mt-6 text-[12px]">
      {{ t('createAccount.alreadyRegistered') }}
      <RouterLink :to="{ name: 'sign-in', query: landingQuery(route.query) }" class="link-quiet">{{
        t('signIn.title')
      }}</RouterLink
      >.
    </p>
  </div>
</template>
