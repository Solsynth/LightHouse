<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { computed } from 'vue'
import { ArrowRight16, CloudOffline16, Login16, Moon16, Renew16, Sun16 } from '@carbon/icons-vue'

import BrandMark from './BrandMark.vue'
import IconButton from './IconButton.vue'
import { useSessionStore } from '@/stores/session'
import { useUiStore } from '@/stores/ui'

const session = useSessionStore()
const ui = useUiStore()
const { t } = useI18n()

const state = computed(() => session.state)
</script>

<template>
  <slot v-if="state === 'ready'" />

  <div class="relative flex h-dvh flex-col overflow-hidden bg-base-100 text-base-content">
    <header class="relative z-10 flex h-14 shrink-0 items-center gap-3 px-4 md:px-6">
      <BrandMark :size="21" class="text-primary" />
      <span class="text-[13.5px] font-semibold tracking-[0.01em]">
        {{ t('app.product') }}
      </span>
      <span class="hidden text-[11px] text-faint sm:inline">{{ t('app.fullName') }}</span>
      <IconButton
        class="ml-auto"
        :label="ui.isDark ? t('app.switchToLight') : t('app.switchToDark')"
        @click="ui.toggleTheme()"
      >
        <Sun16 v-if="ui.isDark" />
        <Moon16 v-else />
      </IconButton>
    </header>

    <main class="relative z-10 flex flex-1 items-center justify-center overflow-y-auto px-4 py-8">
      <Transition
        mode="out-in"
        enter-active-class="transition duration-300 ease-[var(--ease-sheet)]"
        enter-from-class="opacity-0 translate-y-2"
        leave-active-class="transition duration-100 ease-in"
        leave-to-class="opacity-0"
      >
        <div
          v-if="state === 'loading'"
          key="loading"
          class="relative w-full max-w-[440px] overflow-hidden rounded-[30px] bg-base-200 px-8 py-10 shadow-[0_50px_120px_-70px_rgb(0_0_0/0.95)]"
        >
          <BrandMark :size="34" class="text-primary" />
          <h1 class="display-title mt-6 text-[30px] leading-none">{{ t('app.product') }}</h1>
          <p class="voice mt-2">{{ t('app.fullName') }}</p>
          <div class="loading-scan mt-9 h-px w-full bg-base-300/60" />
          <p class="mt-4 text-[11px] text-faint">{{ t('session.connecting') }}</p>
        </div>

        <div
          v-else-if="state === 'signed-out'"
          key="signed-out"
          class="relative w-full max-w-[500px] overflow-hidden rounded-[30px] bg-base-200 px-8 py-9 shadow-[0_50px_120px_-70px_rgb(0_0_0/0.95)] sm:px-10 sm:py-11"
        >
          <span class="chip text-[11px]">
            <Login16 aria-hidden="true" />
            {{ t('session.signInRequired') }}
          </span>
          <h1 class="display-title mt-5 max-w-[380px] text-[34px] leading-[1.02] sm:text-[40px]">
            {{ t('session.signInTitle') }}
          </h1>
          <p class="voice mt-4 max-w-[400px]">
            {{ t('session.signInBody') }}
          </p>

          <div class="mt-8 flex flex-wrap items-center gap-2">
            <a :href="session.authUrl" class="btn btn-primary h-11 px-5">
              {{ t('session.signIn') }}
              <ArrowRight16 class="ml-0.5" />
            </a>
          </div>
        </div>

        <div
          v-else
          key="offline"
          class="relative w-full max-w-[500px] overflow-hidden rounded-[30px] bg-base-200 px-8 py-9 shadow-[0_50px_120px_-70px_rgb(0_0_0/0.95)] sm:px-10 sm:py-11"
        >
          <span class="chip text-[11px] text-error">
            <CloudOffline16 aria-hidden="true" />
            {{ t('error.storageUnreachable') }}
          </span>
          <h1 class="display-title mt-5 text-[32px] leading-[1.05] sm:text-[38px]">
            {{ t('error.storageUnreachable') }}
          </h1>
          <p class="voice mt-3 max-w-[400px]">{{ t('error.storageBody') }}</p>

          <div v-if="session.error" class="mt-5 rounded-[16px] bg-error/12 px-4 py-3">
            <div class="text-[10.5px] font-semibold text-error/80">{{ t('session.details') }}</div>
            <p class="mt-1.5 font-mono text-[11px] text-error">{{ session.error }}</p>
          </div>

          <div class="mt-8 flex flex-wrap items-center gap-2">
            <button class="btn btn-primary h-11 px-5" type="button" @click="session.retry()">
              <Renew16 />
              {{ t('session.tryAgain') }}
            </button>
          </div>
        </div>
      </Transition>
    </main>

    <footer
      class="relative z-10 flex shrink-0 items-center gap-2 px-5 pb-4 text-[11px] text-faint md:px-7"
    >
      <span>{{ t('app.product') }}</span>
      <span class="text-line/70" aria-hidden="true">/</span>
      <span>{{ t('app.network') }}</span>
      <span class="ml-auto flex items-center gap-1.5">
        <span
          class="dot"
          :class="state === 'loading' ? 'bg-primary pulse-soft' : 'bg-error'"
          aria-hidden="true"
        />
        {{ state === 'loading' ? t('session.connectingIndicator') : t('session.signedOut') }}
      </span>
    </footer>
  </div>
</template>
