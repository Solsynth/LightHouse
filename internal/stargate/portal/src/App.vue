<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Moon16, Sun16, UserAvatar16 } from '@carbon/icons-vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, RouterView, useRoute } from 'vue-router'

import { useNoticeStore } from '@/stores/notice'
import { useSessionStore } from '@/stores/session'
import { useUiStore } from '@/stores/ui'
import { applyRouteTitle, externalSignInUrl } from '@/router'
import { apiUrl } from '@/lib/api/client'
import type { Locale } from '@/lib/prefs'
import ElevationSheet from '@/components/ElevationSheet.vue'
import ConfuseSpinner from '@/components/ConfuseSpinner.vue'
import TextField from '@/components/TextField.vue'
import StatusNotice from '@/components/StatusNotice.vue'
import AdminRail from '@/components/AdminRail.vue'

const session = useSessionStore()
const notice = useNoticeStore()
const ui = useUiStore()
const { t, locale } = useI18n()
const route = useRoute()

const booting = computed(() => route.matched.length === 0)
const fullBleed = computed(() => Boolean(route.meta.fullBleed))
const isAdmin = computed(() => Boolean(route.meta.admin))
const cardWidth = computed(() => {
  if (route.meta.narrow) return 'max-w-[460px]'
  if (route.meta.full) return 'max-w-none'
  return 'max-w-[460px]'
})

const picture = computed(() => session.account?.profile?.picture)
const pictureUrl = computed(
  () =>
    session.account?.profile?.picture?.url ||
    apiUrl(`/accounts/${encodeURIComponent(session.account?.name ?? session.identity?.name ?? '')}/picture`),
)
const avatarFailed = ref(false)
const menuOpen = ref(false)
const menuRoot = ref<HTMLElement | null>(null)

function closeMenuOutside(event: MouseEvent) {
  if (!menuRoot.value?.contains(event.target as Node)) menuOpen.value = false
}

async function signOut() {
  menuOpen.value = false
  await session.signOut()
  notice.ok(t('app.sessionEnded'))
  window.location.assign(externalSignInUrl('/admin'))
}

onMounted(() => document.addEventListener('click', closeMenuOutside))
onBeforeUnmount(() => document.removeEventListener('click', closeMenuOutside))
watch(
  () => route.fullPath,
  () => {
    menuOpen.value = false
  },
)
watch(
  () => session.account?.profile?.picture?.id,
  () => {
    avatarFailed.value = false
  },
)
watch(locale, () => applyRouteTitle(route.meta))

const year = new Date().getFullYear()

function changeLocale(event: Event) {
  ui.setLocale((event.target as HTMLSelectElement).value as Locale)
}
</script>

<template>
  <div
    class="relative flex min-h-dvh flex-col items-center"
    :class="fullBleed ? '' : 'sm:px-page sm:py-14'"
  >
    <a
      href="#main"
      class="sr-only focus:not-sr-only focus:absolute focus:left-4 focus:top-4 focus:z-50 focus:bg-base-300 focus:px-3 focus:py-2 focus:text-xs"
    >
      {{ t('app.skipToContent') }}
    </a>

    <div
      class="relative z-10 flex w-full flex-1 flex-col items-center"
      :class="fullBleed ? 'justify-start' : 'justify-center'"
    >
      <div
        class="w-full"
        :class="
          fullBleed
            ? 'flex flex-1 flex-col'
            : 'max-sm:flex max-sm:max-w-none max-sm:flex-1 max-sm:flex-col ' + cardWidth
        "
      >
        <main
          id="main"
          :class="
            fullBleed
              ? 'flex flex-1 flex-col bg-base-100/40 max-sm:pt-safe'
              : 'max-sm:flex max-sm:flex-1 max-sm:flex-col overflow-hidden rounded-sheet bg-base-200/50 shadow-[0_24px_60px_-40px_rgb(0_0_0/0.55)] max-sm:rounded-none max-sm:shadow-none max-sm:pt-safe'
          "
        >
          <div
            class="flex items-center justify-between gap-4 py-3.5"
            :class="fullBleed ? 'px-shell sm:px-shell-wide' : 'px-shell'"
          >
            <RouterLink to="/admin" class="group flex items-center gap-2.5" :aria-label="t('app.titles.admin')">
              <span
                class="brand-mark brand-mark-live h-[22px] w-[22px] shrink-0"
                aria-hidden="true"
              />
              <span class="text-[13px] font-semibold tracking-[0.14em] text-base-content">
                SOLARPASS PORTAL
              </span>
              <span class="hidden text-2xs tracking-[0.04em] text-faint sm:inline">
                {{ t('app.network') }}
              </span>
            </RouterLink>

            <div v-if="session.signedIn" class="flex items-center gap-3">
              <span
                v-if="session.elevated"
                class="hidden items-center gap-1.5 text-2xs text-primary sm:flex"
                :title="t('app.elevatedHint')"
              >
                <span class="dot bg-primary" />
                {{ t('app.elevated') }}
              </span>
              <div ref="menuRoot" class="dropdown dropdown-end" @keydown.esc="menuOpen = false">
                <button
                  type="button"
                  class="block shrink-0"
                  :title="session.account?.name"
                  :aria-label="session.account?.name"
                  aria-haspopup="menu"
                  :aria-expanded="menuOpen"
                  @click="menuOpen = !menuOpen"
                >
                  <img
                    v-if="picture && !avatarFailed"
                    :src="pictureUrl"
                    alt=""
                    class="h-6 w-6 rounded-full object-cover"
                    @error="avatarFailed = true"
                  />
                  <span
                    v-else
                    class="flex h-6 w-6 items-center justify-center rounded-full bg-base-300/60 text-faint"
                  >
                    <UserAvatar16 aria-hidden="true" />
                  </span>
                </button>
                <ul
                  v-if="menuOpen"
                  class="menu-plate dropdown-content z-50 mt-2 w-48 p-1.5 text-xs"
                >
                  <li>
                    <button
                      type="button"
                      class="post-menu-row hover:!bg-error/10 hover:!text-error"
                      @click="signOut"
                    >
                      {{ t('app.signOut') }}
                    </button>
                  </li>
                </ul>
              </div>
            </div>
          </div>

          <div class="page-region" :class="isAdmin ? 'overflow-visible' : ''">
            <div
              v-if="booting"
              class="flex min-h-[260px] flex-col items-center justify-center px-shell py-14 text-center sm:px-shell-wide"
              role="status"
              aria-live="polite"
            >
              <ConfuseSpinner text="0.o o.0" size="3.5rem" font-size="1.5rem" class="text-primary" />
              <p class="mt-3 text-2xs tracking-[0.06em] text-faint">{{ t('common.loading') }}</p>
            </div>
            <div v-else class="px-shell py-7 sm:px-shell-wide sm:py-9">
              <div
                :class="
                  isAdmin
                    ? 'mx-auto flex w-full max-w-[1560px] flex-col lg:flex-row lg:gap-7'
                    : ''
                "
              >
                <AdminRail v-if="isAdmin" />
                <div :class="isAdmin ? 'min-w-0 flex-1' : ''">
                  <RouterView v-slot="{ Component }">
                    <component :is="Component" />
                  </RouterView>
                </div>
              </div>
            </div>
          </div>
        </main>
      </div>
    </div>

    <footer
      class="relative z-10 flex w-full flex-wrap items-center justify-between gap-x-4 gap-y-2 text-2xs text-faint"
      :class="
        fullBleed
          ? 'mt-0 rounded-card bg-base-200/40 px-shell py-3.5 sm:px-shell-wide max-sm:rounded-none max-sm:pb-safe'
          : [
              'mt-8 max-sm:mt-0 max-sm:max-w-none max-sm:rounded-none max-sm:bg-base-200/50 max-sm:px-shell max-sm:py-3.5 max-sm:pb-safe',
              cardWidth,
            ]
      "
    >
      <span>{{ t('app.copyright', { year }) }}</span>
      <div class="flex items-center gap-3">
        <button
          type="button"
          class="btn btn-ghost btn-xs px-1.5"
          :title="ui.isDark ? t('app.switchToLight') : t('app.switchToDark')"
          :aria-label="ui.isDark ? t('app.switchToLight') : t('app.switchToDark')"
          @click="ui.toggleTheme()"
        >
          <component :is="ui.isDark ? Sun16 : Moon16" aria-hidden="true" />
        </button>
        <TextField
          size="xs"
          bare
          root-class="footer-locale"
          :model-value="ui.locale"
          as="select"
          :aria-label="t('app.language')"
          @change="changeLocale"
        >
          <option value="en">{{ t('app.languageEnglish') }}</option>
          <option value="zh-CN">{{ t('app.languageChinese') }}</option>
        </TextField>
      </div>
    </footer>

    <StatusNotice />
    <ElevationSheet />
  </div>
</template>
