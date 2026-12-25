<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { authApi } from '@/lib/api'
import ConfuseSpinner from '@/components/ConfuseSpinner.vue'

/**
 * Renders the deployment's captcha provider (Cap proof of work, Cloudflare
 * Turnstile, hCaptcha, or reCAPTCHA) and emits the token. The provider script
 * is loaded on demand and the widget is removed on unmount so repeating a form
 * does not stack widgets.
 */
interface Props {
  provider?: string
  apiKey?: string
  endpoint?: string
  scriptUrl?: string
  /** Ask the gateway for a puzzle provider, e.g. on a low-end device. */
  lowEnd?: boolean
  prefer?: 'pow' | 'puzzle'
}

const props = defineProps<Props>()
const emit = defineEmits<{ verified: [token: string] }>()
const { t } = useI18n()

const container = ref<HTMLDivElement | null>(null)
const loading = ref(true)
const error = ref('')

let providerName = ''
let providerKind = ''
let siteKey = ''
let endpoint = ''
let scriptUrl = ''
let widgetId: string | number | null = null
let capElement: HTMLElement | null = null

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

async function render() {
  if (!container.value || !providerName) return
  if (providerName !== 'cap' && providerKind !== 'pow' && !siteKey) return
  cleanup()
  container.value.innerHTML = ''
  error.value = ''
  loading.value = true

  try {
    const w = window as unknown as CaptchaWindow
    if (providerName === 'cap' || providerKind === 'pow') {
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
        if (token) emit('verified', token)
      })
      widget.addEventListener('error', () => {
        loading.value = false
        error.value = t('captchaWidget.unavailable')
      })
      container.value.appendChild(widget)
      capElement = widget
    } else if (providerName === 'cloudflare' || providerName === 'turnstile') {
      await loadScript(
        'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit',
        'captcha-turnstile',
      )
      if (!w.turnstile) throw new Error(t('captchaWidget.initFailed', { provider: 'Turnstile' }))
      widgetId = w.turnstile.render(container.value, {
        sitekey: siteKey,
        callback: (token: string) => emit('verified', token),
        'error-callback': () => {
          loading.value = false
          error.value = t('captchaWidget.unavailable')
        },
      })
    } else if (providerName === 'hcaptcha') {
      await loadScript('https://js.hcaptcha.com/1/api.js?render=explicit', 'captcha-hcaptcha')
      if (!w.hcaptcha) throw new Error(t('captchaWidget.initFailed', { provider: 'hCaptcha' }))
      widgetId = w.hcaptcha.render(container.value, {
        sitekey: siteKey,
        callback: (token: string) => emit('verified', token),
        'error-callback': () => {
          loading.value = false
          error.value = t('captchaWidget.unavailable')
        },
      })
    } else if (providerName === 'recaptcha' || providerName === 'google') {
      await loadScript(
        'https://www.google.com/recaptcha/api.js?render=explicit',
        'captcha-recaptcha',
      )
      if (!w.grecaptcha) throw new Error(t('captchaWidget.initFailed', { provider: 'reCAPTCHA' }))
      widgetId = w.grecaptcha.render(container.value, {
        sitekey: siteKey,
        callback: (token: string) => emit('verified', token),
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
  providerName = props.provider ?? ''
  siteKey = props.apiKey ?? ''
  endpoint = props.endpoint ?? ''
  scriptUrl = props.scriptUrl ?? ''
  const needsConfig =
    !providerName ||
    (providerName === 'cap' ? !endpoint : !siteKey)
  if (needsConfig) {
    try {
      const config = await authApi.captchaConfig({
        low_end: props.lowEnd,
        prefer: props.prefer,
      })
      providerName = providerName || config.provider
      providerKind = config.kind ?? ''
      siteKey = siteKey || config.apiKey
      endpoint = endpoint || config.endpoint || ''
      scriptUrl = scriptUrl || config.scriptUrl || ''
    } catch {
      loading.value = false
      error.value = t('captchaWidget.challengeFailed')
      return
    }
  }
  await render()
})

onUnmounted(cleanup)

defineExpose({ reset: render })
</script>

<template>
  <div class="flex min-h-[68px] w-full flex-col items-center justify-center gap-2">
    <ConfuseSpinner v-if="loading" inline text="0.o o.0" font-size="1rem" class="text-primary" />
    <div v-else-if="error" class="flex flex-col items-center gap-2 text-center">
      <p class="text-2xs text-error">{{ error }}</p>
      <button type="button" class="btn btn-ghost btn-xs" @click="render">
        {{ t('common.retry') }}
      </button>
    </div>
    <div ref="container" class="flex w-full justify-center" />
  </div>
</template>
