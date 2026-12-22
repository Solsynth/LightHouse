<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { FingerprintRecognition16, QrCode16 } from '@carbon/icons-vue'

import { useSignInStore } from '@/stores/signIn'
import { useSessionStore } from '@/stores/session'
import { useNoticeStore } from '@/stores/notice'
import { signInApi, authApi } from '@/lib/api'
import { buildUrl, StargateError } from '@/lib/api/client'
import type { AuthChallenge, AuthFactor } from '@/lib/api/types'
import { codeRequestFactorTypes, factorTypeDescription, factorTypeLabel } from '@/lib/enums'
import { remaining } from '@/lib/format'
import { getAssertion, passkeyFailure, passkeysSupported } from '@/lib/webauthn'
import { deviceIdentity } from '@/lib/device'
import { MODULES } from '@/lib/modules'
import { useModulesStore } from '@/stores/modules'
import {
  handoffTargetUrl,
  isAllowedRedirect,
  landingQuery,
  requestedLanding,
  resolveLanding,
  signInConfig,
  type Landing,
} from '@/lib/signInTarget'
import ProviderMark from '@/components/ProviderMark.vue'
import { providerLabel } from '@/lib/providers'
import FactorRow from '@/components/FactorRow.vue'
import QrLoginPanel from '@/components/QrLoginPanel.vue'
import ConfuseSpinner from '@/components/ConfuseSpinner.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()
const signIn = useSignInStore()
const session = useSessionStore()
const notice = useNoticeStore()
const router = useRouter()
const route = useRoute()

const account = ref('')
const busy = ref(false)
const started = ref(false)
const passkeyFactor = ref<AuthFactor | null>(null)
const codeSentIds = ref<string[]>([])
const selectedFactorId = ref<string | null>(null)
const providers = ref<string[]>([])
const mode = ref<'identify' | 'qr'>('identify')
const modules = useModulesStore()

/**
 * Where this sign-in ends. The address may name another Solar Network app
 * (`?redirectUri=`, for a shared login page) or a page of this console
 * (`?next=`); a target the server's landing policy refuses is dropped, so the
 * sign-in still completes on the account page.
 */
const landing = ref<Landing | null>(null)
const landingRequested = requestedLanding(route.query)
// A provider tile is a plain link, so its return URL has to be final before it
// is clickable. Until the policy answers, the tile renders without an address.
const landingPending = ref(landingRequested !== '')
const landingResolved = resolveLanding(landingRequested).then((resolved) => {
  landing.value = resolved
  landingPending.value = false
  if (landingRequested && resolved === null) notice.fail(t('signIn.errorRedirectRefused'))
  return resolved ?? { target: '/account', kind: 'page' as const }
})

/** The return URL a provider round-trip carries; it must be resolved first. */
const providerReturnUrl = computed(() => landing.value?.target ?? '/account')

/** Social sign-in is a module surface: an unmounted one lists no providers. */
const socialServed = computed(() => modules.hasAll([MODULES.social]))

let pollTimer: number | undefined

/** True while the challenge is being redeemed; also shown to the person. */
const finishing = ref(false)

/**
 * True while the session is being handed to another app. The hand-off mints a
 * single-use code over the network before it can navigate, so without this the
 * sign-in form stays on screen and looks like nothing is happening.
 */
const leaving = ref(false)

/** True once the challenge's approval window has closed unfinished. */
const expired = computed(() => {
  const at = signIn.challenge?.expired_at
  return Boolean(at && new Date(at).getTime() <= Date.now())
})

/**
 * Full-page navigation: the server stores the state and redirects onward. The
 * device id rides along so the session the provider creates is bound to this
 * browser rather than an anonymous device row.
 */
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
    providers.value = await authApi.providers()
  } catch {
    // An older server has no provider listing; hide the section.
    providers.value = []
  }
}

/** A QR sign-in is approved on a phone, so it needs no account or factor. */
async function qrApproved(challengeId: string) {
  if (busy.value) return
  busy.value = true
  try {
    await signInApi.exchange(challengeId)
    await session.load()
    signIn.reset()
    notice.ok(t('signIn.noticeSignedIn'))
    await leave()
  } catch (caught) {
    notice.fail(messageOf(caught))
    mode.value = 'identify'
  } finally {
    busy.value = false
  }
}

const needsCode = (factor: AuthFactor) => codeRequestFactorTypes[factor.type] === true
const canUsePasskey = computed(() => passkeySupported && passkeyFactor.value !== null)
const passkeySupported = passkeysSupported()

/**
 * QR sign-in is served by the auth module's challenge surface. An unloaded
 * module read fails open, matching `hasAll`: a transient failure must not hide
 * a way the deployment actually offers.
 */
const qrServed = computed(() => !modules.loaded || modules.capabilities.includes('auth.qr-login'))

/**
 * Passkey and QR are this console's own ways in: they sit together in one row
 * of labelled tiles. Providers are third-party identities and get a row of
 * brand marks only — the mark is the name, and the accessible label spells it
 * out for a screen reader.
 */
const deviceWays = computed(() => {
  const ways: string[] = []
  if (passkeySupported) ways.push('passkey')
  if (qrServed.value) ways.push('qr')
  return ways
})

/** Passkeys have their own assertion endpoint, so the list only offers
 *  factors that submit a secret through the challenge. */
const choiceFactors = computed(() => signIn.factors.filter((factor) => factor.type !== 7))

const selectedFactor = computed(
  () => choiceFactors.value.find((factor) => factor.id === selectedFactorId.value) ?? null,
)

function messageOf(caught: unknown): string {
  if (caught instanceof StargateError) {
    switch (caught.code) {
      case 'AUTH_ACCOUNT_NOT_FOUND':
        return t('signIn.errorAccountNotFound')
      case 'NO_AUTH_FACTORS':
        return t('signIn.errorNoFactors')
      case 'ACCOUNT_LOCKED':
        return caught.detail ?? t('signIn.errorLocked')
      case 'AUTH_SESSION_NOT_TRUSTED':
        return t('signIn.errorUntrusted')
      default:
        return caught.message
    }
  }
  return caught instanceof Error ? caught.message : t('signIn.errorRequestFailed')
}

async function identify() {
  if (!account.value.trim()) return
  busy.value = true
  try {
    await signIn.start(account.value.trim())
    started.value = true
    passkeyFactor.value = signIn.factors.find((factor) => factor.type === 7) ?? null
    if (signIn.complete) await finish()
    else await autoSelect()
  } catch (caught) {
    notice.fail(messageOf(caught))
  } finally {
    busy.value = false
  }
}

/** Account-less passkey sign-in: the authenticator picks the credential. */
async function passkeyDiscoverable() {
  busy.value = true
  try {
    const device = deviceIdentity()
    const start = await signInApi.passkeyDiscoverableStart({
      device_id: device.id,
      device_name: device.name,
      platform: 1,
    })
    const assertion = await getAssertion({
      challenge: start.challenge,
      rpId: start.rp_id,
      allowCredentials: start.allow_credentials,
      timeout: start.timeout,
      userVerification: start.user_verification,
    })
    const next = await signInApi.passkeyDiscoverableComplete(start.auth_challenge_id, assertion)
    if (await continuePasskey(next)) return
    await signInApi.exchange(start.auth_challenge_id)
    await session.load()
    notice.ok(t('signIn.noticePasskey'))
    await leave()
  } catch (caught) {
    notice.fail(caught instanceof StargateError ? messageOf(caught) : passkeyFailure(caught))
  } finally {
    busy.value = false
  }
}

/** Challenge-bound passkey: the server names the registered credentials. */
async function passkeyBound() {
  if (!signIn.challenge || !passkeyFactor.value) return
  busy.value = true
  try {
    const start = await signInApi.passkeyStart(signIn.challenge.id)
    const assertion = await getAssertion({
      challenge: start.challenge,
      rpId: start.rp_id,
      allowCredentials: start.allow_credentials,
      timeout: start.timeout,
      userVerification: start.user_verification,
    })
    const next = await signInApi.passkeyComplete(signIn.challenge.id, assertion)
    if (await continuePasskey(next)) return
    await finish()
  } catch (caught) {
    notice.fail(caught instanceof StargateError ? messageOf(caught) : passkeyFailure(caught))
  } finally {
    busy.value = false
  }
}

/**
 * Adopts the challenge a passkey assertion advanced. A risky login can still
 * owe steps after the assertion, so its answer is not necessarily settled: the
 * ordinary factor picker finishes what remains instead of redeeming a
 * challenge the server still counts unfinished.
 *
 * Returns true when steps are still owed and the picker took over.
 */
async function continuePasskey(next: AuthChallenge): Promise<boolean> {
  if (next.step_remain === 0) return false
  await signIn.adopt(next)
  started.value = true
  passkeyFactor.value = null
  selectedFactorId.value = null
  await autoSelect()
  return true
}

/** Picks the factor the person will satisfy, and issues a code when the
 *  factor needs one. Selecting is explicit so a code is never sent for a
 *  method the person did not choose. */
async function chooseFactor(factor: AuthFactor) {
  selectedFactorId.value = factor.id
  if (needsCode(factor) && !codeSentIds.value.includes(factor.id)) await sendCode(factor)
}

/** With one usable factor there is nothing to choose; go straight to it. */
async function autoSelect() {
  if (selectedFactor.value) return
  const only = choiceFactors.value[0]
  if (choiceFactors.value.length === 1 && only) await chooseFactor(only)
}

async function sendCode(factor: AuthFactor | null) {
  if (!factor) return
  try {
    await signIn.requestCode(factor.id)
    codeSentIds.value = [...codeSentIds.value, factor.id]
    notice.ok(t('signIn.noticeCodeSent', { factor: factorTypeLabel(factor.type) }))
  } catch (caught) {
    notice.fail(messageOf(caught))
  }
}

async function submit(factor: AuthFactor | null, secret: string) {
  if (!factor) return
  try {
    await signIn.submitFactor(factor.id, secret)
    codeSentIds.value = codeSentIds.value.filter((id) => id !== factor.id)
    if (signIn.complete) {
      await finish()
      return
    }
    // The used factor is gone. With several methods left, return to the
    // chooser instead of guessing which one the next step should use.
    selectedFactorId.value = null
    await autoSelect()
  } catch (caught) {
    notice.fail(messageOf(caught))
  }
}

/**
 * Leaves for wherever this sign-in ends.
 *
 * A console page is a router push. An origin that shares the session cookie is
 * a plain full-page navigation: the browser already holds the session there, so
 * nothing has to be minted. An origin the cookie cannot reach (one Domain
 * attribute, and the browser refuses a Domain that does not match the request
 * host) gets a single-use code instead, which its own server redeems for tokens
 * on its own domain. Only that third case can fail; a refused target never
 * navigates away to arrive signed out.
 */
async function leave() {
  const { target, kind } = await landingResolved
  if (kind === 'page') {
    await router.replace(target)
    return
  }
  leaving.value = true
  if (kind === 'shared') {
    window.location.assign(target)
    return
  }
  try {
    window.location.assign(await handoffTargetUrl(target))
  } catch {
    leaving.value = false
    notice.fail(t('signIn.errorRedirectRefused'))
    await router.replace('/account')
  }
}

/**
 * The origin of the page that opened this popup, when the landing policy
 * allows handing it a session, or '' when it cannot be proven.
 *
 * Browsers do not expose `window.opener.location` cross-origin, but the
 * popup's referrer names the opener. Without a referrer (or with an origin
 * the server's policy refuses) nothing may be posted: a page that merely
 * opened this window must not receive a session token.
 */
async function allowedOpenerOrigin(): Promise<string> {
  if (!document.referrer) return ''
  let origin = ''
  try {
    origin = new URL(document.referrer).origin
  } catch {
    return ''
  }
  if (origin === 'null' || !origin) return ''
  const config = await signInConfig()
  return isAllowedRedirect(`${origin}/`, config) ? origin : ''
}

/** Posts the session token to the verified opener origin only. */
function notifyOpener(token: string | undefined, origin: string) {
  if (!origin || !window.opener) return
  try {
    window.opener.postMessage(
      { channel: 'snfs-picker', type: 'picker:auth-success', token },
      origin,
    )
  } catch {}
}

async function finish() {
  // A poll that settles at the same moment must not redeem the single-use
  // code twice: the server answers the second attempt with "expired".
  if (finishing.value) return
  finishing.value = true
  stopPolling()
  busy.value = true
  try {
    const pair = await signIn.exchange()
    await session.load()
    signIn.reset()
    // The attempt is over, so the view must not keep rendering its challenge
    // while the landing navigation is still on its way.
    started.value = false
    selectedFactorId.value = null
    codeSentIds.value = []
    notice.ok(t('signIn.noticeSignedIn'))
    if (window.opener && window.location.search.includes('popup=1')) {
      const origin = await allowedOpenerOrigin()
      if (origin) {
        notifyOpener(pair?.token, origin)
        window.close()
        return
      }
    }
    await leave()
  } catch (caught) {
    notice.fail(messageOf(caught))
  } finally {
    busy.value = false
    finishing.value = false
  }
}

function stopPolling() {
  if (pollTimer !== undefined) window.clearInterval(pollTimer)
  pollTimer = undefined
}

/** Cross-device approval completes the challenge server-side; poll for it. */
function startPolling() {
  stopPolling()
  pollTimer = window.setInterval(async () => {
    if (finishing.value || !signIn.challenge || signIn.complete) return
    try {
      await signIn.poll()
    } catch {
      // Transient poll failures should not interrupt the sign-in.
      return
    }
    // The answer may be for an attempt that was reset while it was in flight.
    if (finishing.value || !signIn.challenge) return
    if (signIn.complete) {
      await finish()
      return
    }
    // The server still serves a challenge whose window has closed. Stop
    // watching it instead of repeating an expired read until the person acts.
    if (expired.value) {
      stopPolling()
      notice.fail(t('signIn.errorChallengeExpired'))
    }
  }, 4000)
}

function restart() {
  stopPolling()
  signIn.reset()
  mode.value = 'identify'
  started.value = false
  passkeyFactor.value = null
  selectedFactorId.value = null
  codeSentIds.value = []
  startPolling()
}

onMounted(async () => {
  startPolling()
  void loadProviders()
  if (typeof route.query.account === 'string' && route.query.account.trim() && !account.value) {
    account.value = route.query.account.trim()
  }
  // A provider sign-in the server found risky comes back here with the
  // challenge holding the steps still owed.
  const resumeId = route.query.challenge
  if (typeof resumeId === 'string' && resumeId && !session.signedIn) {
    busy.value = true
    try {
      await signIn.resume(resumeId)
      started.value = true
      passkeyFactor.value = signIn.factors.find((factor) => factor.type === 7) ?? null
      if (signIn.complete) await finish()
      else if (expired.value) {
        stopPolling()
        notice.fail(t('signIn.errorChallengeExpired'))
      } else await autoSelect()
    } catch (caught) {
      notice.fail(messageOf(caught))
    } finally {
      busy.value = false
    }
    return
  }
  // A shared sign-in can be opened by someone who is already signed in (an app
  // links to it, or a previous round trip left the cookie). There is nothing to
  // ask them; resolve the target and hand them back.
  if (session.signedIn) {
    if (window.opener && window.location.search.includes('popup=1')) {
      const origin = await allowedOpenerOrigin()
      if (origin) {
        try {
          const grant = await authApi
            .handoffToken({ target_uri: window.location.href })
            .catch(() => null)
          notifyOpener(grant?.token, origin)
        } catch {}
        window.close()
        return
      }
    }
    if (landingRequested) {
      // The hand-off is still a network round trip; show its loading state now
      // rather than the form for a session that is already signed in.
      leaving.value = true
      void leave()
    }
  }
})
onBeforeUnmount(stopPolling)
</script>

<template>
  <div>
    <div class="mb-8">
      <h1 class="title mt-2 text-2xl text-base-content">
        {{ started ? t('signIn.continueTitle') : t('signIn.title') }}
      </h1>
      <p class="voice mt-2">
        {{ started ? t('signIn.continueIntro') : t('signIn.intro') }}
      </p>
    </div>

    <div
      v-if="finishing || leaving"
      class="flex flex-col items-center py-12 text-center"
      role="status"
      aria-live="polite"
    >
      <ConfuseSpinner text="0.o o.0" class="text-primary" />
      <p class="voice mt-3">{{ leaving ? t('signIn.handingOff') : t('signIn.completing') }}</p>
    </div>

    <Transition v-else name="step" mode="out-in">
      <QrLoginPanel
        v-if="mode === 'qr'"
        key="qr"
        @approved="qrApproved"
        @back="mode = 'identify'"
      />

      <form v-else-if="!started" key="identify" @submit.prevent="identify">
        <TextField
          id="account"
          v-model="account"
          :label="t('signIn.accountLabel')"
          :placeholder="t('signIn.accountPlaceholder')"
          autocomplete="username"
          autocapitalize="off"
          spellcheck="false"
          :disabled="busy"
        />
        <button
          type="submit"
          class="btn btn-primary mt-4 w-full"
          :disabled="busy || !account.trim()"
        >
          <ConfuseSpinner v-if="busy" inline text="0.o o.0" font-size="0.8125rem" />
          {{ busy ? t('signIn.checking') : t('common.continue') }}
        </button>

        <div v-if="deviceWays.length || providers.length" class="mt-5 pt-1">
          <p class="field-label">{{ t('signIn.orContinueWith') }}</p>
          <div v-if="deviceWays.length" class="grid grid-cols-2 gap-2">
            <button
              v-if="passkeySupported"
              type="button"
              class="btn btn-outline"
              :disabled="busy"
              @click="passkeyDiscoverable"
            >
              <FingerprintRecognition16 aria-hidden="true" />
              {{ t('signIn.passkeyTile') }}
            </button>
            <button
              v-if="qrServed"
              type="button"
              class="btn btn-outline"
              :disabled="busy"
              @click="mode = 'qr'"
            >
              <QrCode16 aria-hidden="true" />
              {{ t('signIn.qrTile') }}
            </button>
          </div>
          <div
            v-if="providers.length"
            class="flex flex-wrap items-center gap-2"
            :class="{ 'mt-3': deviceWays.length }"
          >
            <a
              v-for="provider in providers"
              :key="provider"
              :href="landingPending ? undefined : providerUrl(provider)"
              class="btn btn-outline btn-square size-10 text-base-content"
              :class="{ 'pointer-events-none opacity-50': landingPending }"
              :aria-disabled="landingPending"
              :title="providerLabel(provider)"
              :aria-label="t('signIn.continueWith', { provider: providerLabel(provider) })"
            >
              <ProviderMark :provider="provider" />
            </a>
          </div>
        </div>
      </form>

      <div v-else key="challenge">
        <header class="flex items-center justify-between pb-3">
          <div class="min-w-0">
            <p class="truncate text-xs text-base-content">{{ signIn.account }}</p>
            <p class="text-2xs text-faint">
              {{
                t('signIn.stepsRemaining', {
                  remain: signIn.challenge?.step_remain,
                  total: signIn.challenge?.step_total,
                })
              }}
              <template v-if="signIn.challenge?.expired_at">
                · {{ t('signIn.timeLeft', { time: remaining(signIn.challenge.expired_at) }) }}
              </template>
            </p>
          </div>
          <button type="button" class="text-2xs text-dim hover:text-base-content" @click="restart">
            {{ t('signIn.changeAccount') }}
          </button>
        </header>

        <div v-if="!expired" class="pt-4">
          <button
            v-if="canUsePasskey"
            type="button"
            class="btn btn-outline mb-4 w-full"
            :disabled="busy"
            @click="passkeyBound"
          >
            <FingerprintRecognition16 aria-hidden="true" />
            {{ t('signIn.passkeyVerify') }}
          </button>

          <p v-if="!signIn.factors.length" class="py-3 text-xs text-dim">
            {{ t('signIn.waitingOther') }}
          </p>

          <div v-else-if="choiceFactors.length" class="relative">
            <Transition name="step" mode="out-in">
              <div v-if="!selectedFactor" key="choose">
                <p class="field-label">{{ t('signIn.chooseMethod') }}</p>
                <div class="space-y-1.5">
                  <button
                    v-for="factor in choiceFactors"
                    :key="factor.id"
                    type="button"
                    class="flex w-full flex-col rounded-chip bg-base-200/50 px-3.5 py-2.5 text-left transition-colors hover:bg-base-300"
                    :disabled="busy"
                    @click="chooseFactor(factor)"
                  >
                    <span class="text-xs text-base-content">
                      {{ factorTypeLabel(factor.type) }}
                    </span>
                    <span class="mt-0.5 text-2xs text-faint">
                      {{ factorTypeDescription(factor.type) }}
                    </span>
                  </button>
                </div>
              </div>

              <div v-else-if="selectedFactor" key="chosen">
                <div v-if="choiceFactors.length > 1" class="mb-2 flex justify-end">
                  <button
                    type="button"
                    class="text-2xs text-dim hover:text-base-content"
                    @click="selectedFactorId = null"
                  >
                    {{ t('signIn.useAnother') }}
                  </button>
                </div>
                <FactorRow
                  :factor="selectedFactor"
                  :busy="busy"
                  :code-sent="codeSentIds.includes(selectedFactor.id)"
                  :needs-code="needsCode(selectedFactor)"
                  @send-code="sendCode(selectedFactor)"
                  @submit="(secret) => submit(selectedFactor, secret)"
                />
              </div>
            </Transition>
          </div>
        </div>
      </div>
    </Transition>

    <div
      v-if="started && !selectedFactor && !finishing && !expired"
      class="mt-4 flex items-center gap-2 text-2xs text-faint"
    >
      <ConfuseSpinner inline text="0.o o.0" font-size="0.75rem" class="text-primary" />
      <span>{{ t('signIn.watching') }}</span>
    </div>

    <div v-if="!finishing && !leaving" class="mt-8 space-y-1 voice text-[12px] text-faint">
      <p>
        {{ t('signIn.noAccount') }}
        <RouterLink
          :to="{ name: 'create-account', query: landingQuery(route.query) }"
          class="link-quiet"
          >{{ t('signIn.createOne') }}</RouterLink
        >
      </p>
      <p>
        {{ t('signIn.lostPassword') }}
        <RouterLink
          :to="{ name: 'recover', query: landingQuery(route.query) }"
          class="link-quiet"
          >{{ t('signIn.resetByEmail') }}</RouterLink
        >
      </p>
    </div>
  </div>
</template>
