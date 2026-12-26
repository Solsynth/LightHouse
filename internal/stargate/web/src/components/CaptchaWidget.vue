<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { Chip16, Image16 } from '@carbon/icons-vue'

import { authApi } from '@/lib/api'
import type { CaptchaConfig } from '@/lib/api/types'
import ConfuseSpinner from '@/components/ConfuseSpinner.vue'
import TabBox from '@/components/TabBox.vue'
import type { Tab } from '@/components/tab'

/**
 * Renders the deployment's captcha providers (Cap proof of work, Cloudflare
 * Turnstile, hCaptcha, or reCAPTCHA), lets the user switch between PoW and
 * Puzzle kinds when both are available, and emits the solved token. The
 * provider script is loaded on demand and the widget is removed on unmount so
 * repeating a form does not stack widgets.
 */
interface Props {
  config?: CaptchaConfig | null
  provider?: string
  apiKey?: string
  endpoint?: string
  scriptUrl?: string
  /** Ask the gateway for a puzzle provider, e.g. on a low-end device. */
  lowEnd?: boolean
  prefer?: 'pow' | 'puzzle'
  /** Wrap only the challenge widget in the console's gray well card. */
  framed?: boolean
}

type CaptchaKind = 'pow' | 'puzzle'

const props = defineProps<Props>()
const emit = defineEmits<{ verified: [token: string] }>()
const { t } = useI18n()

const container = ref<HTMLDivElement | null>(null)
const loading = ref(true)
const error = ref('')
const options = ref<CaptchaConfig[]>([])
const selectedKind = ref<CaptchaKind | ''>('')
const selectedKey = ref('')

const KIND_ORDER: CaptchaKind[] = ['pow', 'puzzle']

let providerName = ''
let providerKind: CaptchaKind | '' = ''
let siteKey = ''
let endpoint = ''
let scriptUrl = ''
let widgetId: string | number | null = null
let capElement: HTMLElement | null = null
let lastEmitted = ''

const kindTabs = computed<Tab[]>(() => {
  const present = new Set(options.value.map(optionKind))
  return KIND_ORDER.filter((kind) => present.has(kind)).map((kind) => ({
    key: kind,
    label: kind === 'pow' ? t('captchaWidget.pow') : t('captchaWidget.puzzle'),
    icon: kind === 'pow' ? Chip16 : Image16,
  }))
})
const showKindTabs = computed(() => kindTabs.value.length > 1)
const kindProviders = computed(() =>
  options.value.filter((option) => optionKind(option) === selectedKind.value),
)
const showProviderTabs = computed(() => kindProviders.value.length > 1)
const selectedOption = computed<CaptchaConfig | null>(
  () =>
    kindProviders.value.find((option) => option.provider === selectedKey.value) ??
    kindProviders.value[0] ??
    null,
)

interface CaptchaWindow extends Window {
  turnstile?: {
    render: (container: HTMLElement, options: Record<string, unknown>) => string
    remove?: (widgetId: string) => void
  }
  hcaptcha?: {
    render: (container: HTMLElement, options: Record<string, unknown>) => number
    remove?: (widgetId: number) => void
  }
  grecaptcha?: {
    render: (container: HTMLElement, options: Record<string, unknown>) => number
    reset?: (widgetId: number) => void
  }
}

function normalizeProvider(name: string): string {
  const value = (name || '').trim().toLowerCase()
  if (value === 'turnstile') return 'cloudflare'
  if (value === 'google') return 'recaptcha'
  return value
}

function optionKind(option: CaptchaConfig): CaptchaKind {
  if (option.kind === 'pow' || option.kind === 'puzzle') return option.kind
  return normalizeProvider(option.provider) === 'cap' ? 'pow' : 'puzzle'
}

function adaptOption(option: CaptchaConfig): CaptchaConfig {
  return { ...option, kind: optionKind(option) }
}

function providerLabel(provider: string): string {
  switch (normalizeProvider(provider)) {
    case 'cap':
      return 'Cap'
    case 'cloudflare':
      return 'Turnstile'
    case 'hcaptcha':
      return 'hCaptcha'
    case 'recaptcha':
      return 'reCAPTCHA'
    default:
      return provider
  }
}

function accept(token: string) {
  lastEmitted = token
  emit('verified', token)
}

function clearToken() {
  if (!lastEmitted) return
  lastEmitted = ''
  emit('verified', '')
}

function selectKind(key: string) {
  if ((key !== 'pow' && key !== 'puzzle') || selectedKind.value === key) return
  selectedKind.value = key
  selectedKey.value = kindProviders.value[0]?.provider ?? ''
  clearToken()
  void render()
}

function selectProvider(key: string) {
  if (selectedKey.value === key) return
  selectedKey.value = key
  clearToken()
  void render()
}

function loadScript(src: string, id: string): Promise<void> {
  const existing = document.getElementById(id) as HTMLScriptElement | null
  if (existing) {
    if (existing.dataset.loaded === 'true') return Promise.resolve()
    return new Promise((resolve, reject) => {
      existing.addEventListener('load', () => resolve(), { once: true })
      existing.addEventListener(
        'error',
        () => reject(new Error(t('captchaWidget.loadFailed', { src }))),
        {
          once: true,
        },
      )
    })
  }

  return new Promise((resolve, reject) => {
    const script = document.createElement('script')
    script.id = id
    script.src = src
    script.async = true
    script.defer = true
    script.onload = () => {
      script.dataset.loaded = 'true'
      resolve()
    }
    script.onerror = () => reject(new Error(t('captchaWidget.loadFailed', { src })))
    document.head.appendChild(script)
  })
}

function cleanup() {
  if (capElement) {
    capElement.remove()
    capElement = null
  }
  const w = window as unknown as CaptchaWindow
  if (widgetId === null) return
  if (providerName === 'cloudflare' || providerName === 'turnstile') {
    w.turnstile?.remove?.(String(widgetId))
  }
  if (providerName === 'hcaptcha') w.hcaptcha?.remove?.(Number(widgetId))
  if (providerName === 'recaptcha' || providerName === 'google') {
    w.grecaptcha?.reset?.(Number(widgetId))
  }
  widgetId = null
}

async function loadOptions() {
  let base: CaptchaConfig
  if (props.config) {
    base = props.config
  } else {
    base = await authApi.captchaConfig({
      low_end: props.lowEnd,
      prefer: props.prefer,
    })
  }

  let list = (base.available?.length ? base.available : [base])
    .filter((option) => Boolean(option?.provider || option?.endpoint))
    .map(adaptOption)

  if (props.provider) {
    // An explicit provider (for example an embed override) pins the widget to
    // that one provider and hides the kind tabs.
    const wanted = normalizeProvider(props.provider)
    const existing = list.find((option) => normalizeProvider(option.provider) === wanted)
    const override = adaptOption({
      provider: props.provider,
      apiKey: props.apiKey ?? existing?.apiKey ?? '',
      kind: existing?.kind,
      endpoint: props.endpoint ?? existing?.endpoint,
      scriptUrl: props.scriptUrl ?? existing?.scriptUrl,
    })
    list = [existing ? { ...existing, ...override } : override]
  } else if ((props.apiKey || props.endpoint || props.scriptUrl) && list.length) {
    const first = { ...list[0]! }
    if (props.apiKey) first.apiKey = props.apiKey
    if (props.endpoint) first.endpoint = props.endpoint
    if (props.scriptUrl) first.scriptUrl = props.scriptUrl
    list[0] = first
  }

  options.value = list
  if (!list.length) throw new Error(t('captchaWidget.noProvider'))
  const fallback = list[0]!

  const preferredKind: CaptchaKind = props.lowEnd
    ? 'puzzle'
    : props.prefer ??
      (base.kind === 'pow' || base.kind === 'puzzle' ? base.kind : optionKind(fallback))
  const chosen =
    list.find((option) => optionKind(option) === preferredKind) ??
    (base.provider
      ? list.find((option) => normalizeProvider(option.provider) === normalizeProvider(base.provider))
      : undefined) ??
    fallback
  selectedKind.value = optionKind(chosen)
  selectedKey.value = chosen.provider
}

async function render() {
  const option = selectedOption.value
  if (!container.value || !option) return
  const kind = optionKind(option)
  const name = normalizeProvider(option.provider)
  if (kind !== 'pow' && !option.apiKey) return

  cleanup()
  providerName = name
  providerKind = kind
  siteKey = option.apiKey
  endpoint = option.endpoint ?? ''
  scriptUrl = option.scriptUrl ?? ''
  container.value.innerHTML = ''
  error.value = ''
  loading.value = true

  try {
    const w = window as unknown as CaptchaWindow
    if (kind === 'pow' || name === 'cap') {
      if (!endpoint) throw new Error(t('captchaWidget.challengeFailed'))
      if (scriptUrl) {
        // A self-hosted widget script lives next to capd's cached solver WASM;
        // point the widget at those copies instead of jsDelivr.
        try {
          const assetsDir = new URL('./', scriptUrl).toString()
          const capWindow = w as CaptchaWindow & {
            CAP_CUSTOM_WASM_URL?: string
            CAP_CUSTOM_HASHWX_URL?: string
          }
          if (!capWindow.CAP_CUSTOM_WASM_URL) {
            capWindow.CAP_CUSTOM_WASM_URL = `${assetsDir}cap_wasm_bg.wasm`
          }
          if (!capWindow.CAP_CUSTOM_HASHWX_URL) {
            capWindow.CAP_CUSTOM_HASHWX_URL = `${assetsDir}hashwx.wasm`
          }
        } catch {
          // Invalid script URL; loadScript below reports the failure.
        }
      }
      await loadScript(
        scriptUrl || 'https://cdn.jsdelivr.net/npm/cap-widget@0.1.69',
        'captcha-cap',
      )
      const widget = document.createElement('cap-widget')
      widget.setAttribute('data-cap-api-endpoint', endpoint)
      widget.addEventListener('solve', (event) => {
        const token = (event as CustomEvent<{ token?: string }>).detail?.token
        if (token) accept(token)
      })
      widget.addEventListener('error', () => {
        loading.value = false
        error.value = t('captchaWidget.unavailable')
      })
      container.value.appendChild(widget)
      capElement = widget
    } else if (name === 'cloudflare' || name === 'turnstile') {
      await loadScript(
        'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit',
        'captcha-turnstile',
      )
      if (!w.turnstile) throw new Error(t('captchaWidget.initFailed', { provider: 'Turnstile' }))
      widgetId = w.turnstile.render(container.value, {
        sitekey: siteKey,
        callback: (token: string) => accept(token),
        'error-callback': () => {
          loading.value = false
          error.value = t('captchaWidget.unavailable')
        },
      })
    } else if (name === 'hcaptcha') {
      await loadScript('https://js.hcaptcha.com/1/api.js?render=explicit', 'captcha-hcaptcha')
      if (!w.hcaptcha) throw new Error(t('captchaWidget.initFailed', { provider: 'hCaptcha' }))
      widgetId = w.hcaptcha.render(container.value, {
        sitekey: siteKey,
        callback: (token: string) => accept(token),
        'error-callback': () => {
          loading.value = false
          error.value = t('captchaWidget.unavailable')
        },
      })
    } else if (name === 'recaptcha' || name === 'google') {
      await loadScript(
        'https://www.google.com/recaptcha/api.js?render=explicit',
        'captcha-recaptcha',
      )
      if (!w.grecaptcha) throw new Error(t('captchaWidget.initFailed', { provider: 'reCAPTCHA' }))
      widgetId = w.grecaptcha.render(container.value, {
        sitekey: siteKey,
        callback: (token: string) => accept(token),
        'error-callback': () => {
          loading.value = false
          error.value = t('captchaWidget.unavailable')
        },
      })
    } else {
      throw new Error(t('captchaWidget.noProvider'))
    }
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : t('captchaWidget.challengeFailed')
  } finally {
    loading.value = false
  }
}

onMounted(async () => {
  try {
    await loadOptions()
  } catch (caught) {
    loading.value = false
    error.value = caught instanceof Error ? caught.message : t('captchaWidget.challengeFailed')
    return
  }
  await render()
})

onUnmounted(cleanup)

defineExpose({ reset: render })
</script>

<template>
  <div class="flex w-full flex-col gap-3">
    <div v-if="showKindTabs" class="flex w-full justify-center">
      <TabBox
        flush
        full
        :tabs="kindTabs"
        :active="selectedKind"
        :label="t('captchaWidget.providerTabs')"
        @select="selectKind"
      />
    </div>
    <div v-if="showProviderTabs" class="flex flex-wrap justify-center gap-1">
      <button
        v-for="option in kindProviders"
        :key="option.provider"
        type="button"
        class="btn btn-xs"
        :class="option.provider === selectedKey ? 'btn-primary' : 'btn-ghost'"
        :aria-pressed="option.provider === selectedKey"
        @click="selectProvider(option.provider)"
      >
        {{ providerLabel(option.provider) }}
      </button>
    </div>
    <slot />
    <div :class="framed ? 'well flex w-full justify-center px-4 py-5' : 'flex w-full justify-center'">
      <div class="flex min-h-[68px] w-full flex-col items-center justify-center gap-2">
        <ConfuseSpinner
          v-if="loading"
          inline
          text="0.o o.0"
          font-size="1rem"
          class="text-primary"
        />
        <div v-else-if="error" class="flex flex-col items-center gap-2 text-center">
          <p class="text-2xs text-error">{{ error }}</p>
          <button type="button" class="btn btn-ghost btn-xs" @click="render">
            {{ t('common.retry') }}
          </button>
        </div>
        <div ref="container" class="flex w-full justify-center" />
      </div>
    </div>
  </div>
</template>
