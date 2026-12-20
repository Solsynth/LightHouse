<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'

import { useModulesStore } from '@/stores/modules'
import { useNoticeStore } from '@/stores/notice'
import { MODULES } from '@/lib/modules'
import { deviceIdentity } from '@/lib/device'
import {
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

const form = ref({
  email: '',
  name: '',
  password: '',
})
const captcha = ref<CaptchaConfig | null>(null)
const captchaToken = ref('')
const busy = ref(false)
const fieldErrors = ref<Record<string, string[]>>({})
const providers = ref<string[]>([])

const landing = ref<Landing | null>(null)
const landingRequested = requestedLanding(route.query)
const landingPending = ref(landingRequested !== '')

void resolveLanding(landingRequested).then((resolved) => {
  landing.value = resolved
  landingPending.value = false
  if (landingRequested && resolved === null) notice.fail(t('signIn.errorRedirectRefused'))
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

const nameProblem = computed(() => {
  const value = form.value.name
  if (!value) return ''
  if (!/^[A-Za-z0-9_-]{2,256}$/.test(value)) {
    return t('createAccount.usernameProblem')
  }
  return ''
})

const emailProblem = computed(() => {
  const value = form.value.email
  if (!value) return ''
  if (value.includes('+')) return t('createAccount.emailPlusProblem')
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value)) return t('createAccount.emailInvalidProblem')
  return ''
})

const passwordProblem = computed(() => {
  const value = form.value.password
  if (!value) return ''
  if (value.length < 4) return t('createAccount.passwordTooShort')
  if (value.length > 128) return t('createAccount.passwordTooLong')
  return ''
})

const valid = computed(
  () =>
    form.value.name.length > 1 &&
    form.value.email.length > 0 &&
    form.value.password.length >= 4 &&
    !nameProblem.value &&
    !emailProblem.value &&
    !passwordProblem.value,
)

async function submit() {
  if (!valid.value || busy.value) return
  busy.value = true
  fieldErrors.value = {}
  try {
    const name = form.value.name.trim()
    const language = locale.value.toLowerCase().startsWith('zh') ? 'zh-cn' : 'en-us'
    await signInApi.register({
      name,
      nick: name,
      email: form.value.email.trim(),
      password: form.value.password,
      language,
      captcha_token: captchaToken.value,
    })
    notice.ok(t('createAccount.noticeCreated'))
    await router.push({ name: 'sign-in', query: landingQuery(route.query) })
  } catch (caught) {
    if (caught instanceof StargateError) fieldErrors.value = caught.fields ?? {}
    notice.fail(caught instanceof Error ? caught.message : t('createAccount.errorCreateFailed'))
  } finally {
    busy.value = false
  }
}

onMounted(async () => {
  if (typeof route.query.captcha_tk === 'string') {
    captchaToken.value = route.query.captcha_tk
    await router.replace({ name: 'create-account', query: landingQuery(route.query) })
  }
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
    <div class="mb-7">
      <h1 class="title mt-2 text-2xl text-base-content">{{ t('createAccount.title') }}</h1>
      <p class="voice mt-2">{{ t('createAccount.intro') }}</p>
    </div>

    <!-- One-click OIDC registration (Google, GitHub, etc.) -->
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

      <div v-if="secondaryProviders.length" class="flex flex-wrap items-center gap-2 pt-1">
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

    <!-- Minimal 3-field email sign-up -->
    <form class="space-y-3.5" @submit.prevent="submit">
      <TextField
        id="email"
        v-model="form.email"
        :label="t('createAccount.email')"
        size="md"
        type="email"
        autocomplete="email"
        autocapitalize="off"
        spellcheck="false"
        :disabled="busy"
        :invalid="Boolean(emailProblem || fieldErrors.email)"
        :hint="emailProblem || fieldErrors.email?.[0]"
      />

      <TextField
        id="name"
        v-model="form.name"
        :label="t('createAccount.username')"
        size="md"
        autocomplete="username"
        autocapitalize="off"
        spellcheck="false"
        placeholder="littlesheep"
        :disabled="busy"
        :invalid="Boolean(nameProblem || fieldErrors.name)"
        :hint="nameProblem || fieldErrors.name?.[0]"
      />

      <TextField
        id="password"
        v-model="form.password"
        :label="t('createAccount.password')"
        size="md"
        type="password"
        autocomplete="new-password"
        :disabled="busy"
        :invalid="Boolean(passwordProblem || fieldErrors.password)"
        :hint="passwordProblem || fieldErrors.password?.[0]"
      />

      <div v-if="captcha" class="pt-1">
        <p class="field-label">{{ t('createAccount.verification') }}</p>
        <CaptchaWidget
          :provider="captcha.provider"
          :api-key="captcha.apiKey"
          @verified="captchaToken = $event"
        />
      </div>

      <button type="submit" class="btn btn-primary mt-2 w-full" :disabled="busy || !valid">
        <ConfuseSpinner v-if="busy" inline text="0.o o.0" font-size="0.8125rem" />
        {{ busy ? t('createAccount.creating') : t('createAccount.submit') }}
      </button>
    </form>

    <p class="voice mt-6 text-[12px]">
      {{ t('createAccount.alreadyRegistered') }}
      <RouterLink :to="{ name: 'sign-in', query: landingQuery(route.query) }" class="link-quiet">{{
        t('signIn.title')
      }}</RouterLink
      >.
    </p>
  </div>
</template>
