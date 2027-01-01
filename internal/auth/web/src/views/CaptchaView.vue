<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'

import CaptchaWidget from '@/components/CaptchaWidget.vue'
import { CopyButton } from '@solsynth/island-ui'
import { authApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import { captchaCookieDomain, setManagedCaptchaCookie } from '@/lib/captchaCookie'
import { isAllowedCaptchaRedirect, signInConfig } from '@/lib/signInTarget'

const { t } = useI18n()
const route = useRoute()
const widget = ref<InstanceType<typeof CaptchaWidget> | null>(null)
const error = ref('')
const verified = ref(false)
const tokenValue = ref('')
const verifying = ref(false)
const managedExchanging = ref(false)
const serverVerified = ref<boolean | null>(null)

const redirectUri = computed(() =>
  typeof route.query.redirect_uri === 'string' ? route.query.redirect_uri : '',
)
const managed = computed(() => route.query.mode === 'managed')
const targetWebsite = computed(() => {
  if (!managed.value || !redirectUri.value) return ''
  try {
    const url = new URL(redirectUri.value, window.location.origin)
    if (url.protocol === 'http:' || url.protocol === 'https:') return url.host
  } catch {
    // Invalid redirect addresses are reported after the challenge is solved.
  }
  return ''
})
const providerOverride = computed(() =>
  typeof route.query.provider === 'string' ? route.query.provider : undefined,
)
const apiKeyOverride = computed(() =>
  typeof route.query.apiKey === 'string'
    ? route.query.apiKey
    : typeof route.query.sitekey === 'string'
      ? route.query.sitekey
      : undefined,
)
const embedded = computed(
  () =>
    route.query.embed === '1' ||
    (typeof window !== 'undefined' && window.parent !== window),
)

async function accept(token: string) {
  const value = token.trim()
  if (!value) {
    verified.value = false
    tokenValue.value = ''
    serverVerified.value = null
    error.value = ''
    return
  }

  error.value = ''
  tokenValue.value = value
  serverVerified.value = null

  // Other origins embed this page in an iframe and read the token from the
  // message channel; direct visitors continue to the redirect target instead.
  if (window.parent !== window) {
    window.parent.postMessage(`captcha_tk=${value}`, '*')
  }

  if (redirectUri.value) {
    // The redirect target comes from the address bar. Only the deployment's
    // own sites, registered hand-off hosts, or trusted native app schemes
    // (such as `solian://captcha`) may receive the token.
    const config = await signInConfig()
    if (!isAllowedCaptchaRedirect(redirectUri.value, config)) {
      error.value = t('captcha.errorInvalidRedirect')
      return
    }
    if (managed.value) {
      if (managedExchanging.value) return
      managedExchanging.value = true
      try {
        const verification = await authApi.verifyCaptcha(value, { action: 'risk' })
        const proof = verification.token ?? ''
        if (!proof) throw new Error(t('captcha.errorVerify'))
        const expiresIn =
          typeof verification.expires_in === 'number' && verification.expires_in > 0
            ? verification.expires_in
            : 600
        const url = new URL(redirectUri.value, window.location.origin)
        url.searchParams.delete('captcha_tk')
        if (captchaCookieDomain(redirectUri.value, config)) {
          setManagedCaptchaCookie(proof, expiresIn, redirectUri.value, config)
          window.location.assign(url.toString())
        } else if (url.protocol === 'http:' || url.protocol === 'https:') {
          // Target outside the captcha deployment's cookie domain (for
          // example src.solsynth.dev behind Blade): let the target's Blade
          // handoff set a first-party CaptchaToken cookie, then return to the
          // clean path without any token in the final URL.
          const callback = new URL('/__blade/captcha/callback', url.origin)
          callback.searchParams.set('token', proof)
          callback.searchParams.set(
            'redirect',
            url.pathname + url.search + url.hash,
          )
          window.location.assign(callback.toString())
        } else {
          setManagedCaptchaCookie(proof, expiresIn, redirectUri.value, config)
          window.location.assign(url.toString())
        }
      } catch (caught) {
        error.value =
          caught instanceof StargateError
            ? caught.message
            : caught instanceof Error
              ? caught.message
              : t('captcha.errorVerify')
        widget.value?.reset()
      } finally {
        managedExchanging.value = false
      }
      return
    }
    try {
      const url = new URL(redirectUri.value, window.location.origin)
      url.searchParams.set('captcha_tk', value)
      window.location.assign(url.toString())
    } catch {
      error.value = t('captcha.errorInvalidRedirect')
    }
    return
  }

  if (window.parent === window) {
    verified.value = true
  }
}

async function verifyWithServer() {
  if (!tokenValue.value || verifying.value) return
  verifying.value = true
  error.value = ''
  try {
    await authApi.verifyCaptcha(tokenValue.value)
    serverVerified.value = true
  } catch (caught) {
    serverVerified.value = false
    error.value =
      caught instanceof StargateError ? caught.message : t('captchaWidget.challengeFailed')
  } finally {
    verifying.value = false
  }
}

function resetChallenge() {
  verified.value = false
  tokenValue.value = ''
  serverVerified.value = null
  error.value = ''
  widget.value?.reset()
}
</script>

<template>
  <div :class="embedded ? 'flex min-h-[160px] flex-col items-center justify-center' : ''">
    <template v-if="!embedded">
      <h1 class="title mt-2 text-2xl text-base-content">{{ t('captcha.title') }}</h1>
      <p class="voice mt-2">
        {{ t('captcha.intro') }}
      </p>
    </template>

    <CaptchaWidget
      ref="widget"
      framed
      :class="embedded ? '' : 'mt-6'"
      :provider="providerOverride"
      :api-key="apiKeyOverride"
      @verified="accept"
    >
      <p
        v-if="managed && targetWebsite && !embedded"
        class="w-full rounded-chip bg-primary/10 px-3.5 py-2.5 text-center text-xs text-primary"
        role="status"
      >
        {{ t('captcha.continuingTo', { website: targetWebsite }) }}
      </p>
    </CaptchaWidget>

    <div v-if="verified && !embedded && !redirectUri" class="mt-4 space-y-3">
      <p class="note note-success">
        {{ t('captcha.verified') }}
      </p>
      <div class="rounded-chip bg-raised px-3.5 py-2.5">
        <div class="flex items-center justify-between gap-2">
          <span class="text-2xs text-faint">captcha_tk</span>
          <div class="flex items-center gap-1.5">
            <CopyButton
              :value="tokenValue"
              :label="t('common.copy')"
              :copied-label="t('common.copied')"
            />
            <button
              type="button"
              class="btn btn-ghost btn-xs"
              :disabled="verifying"
              @click="verifyWithServer"
            >
              {{ verifying ? t('common.loading') : t('captcha.verifyServer') }}
            </button>
            <button type="button" class="btn btn-ghost btn-xs" @click="resetChallenge">
              {{ t('common.retry') }}
            </button>
          </div>
        </div>
        <p class="mt-1.5 truncate font-mono text-2xs text-dim">{{ tokenValue }}</p>
      </div>
      <p v-if="serverVerified === true" class="note note-success">
        {{ t('captcha.serverVerified') }}
      </p>
    </div>

    <p v-if="!redirectUri && !embedded" class="voice mt-4 text-[12px]">
      {{ t('captcha.tokenNote') }}
    </p>
    <p v-if="error" class="note note-error mt-4">{{ error }}</p>
  </div>
</template>
