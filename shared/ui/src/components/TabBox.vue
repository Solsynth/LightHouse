<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, resolveComponent, watch, type Component } from 'vue'

import type { ConsoleTab } from '../types'

/**
 * The console's boxed tab strip: a tonal rail whose active tab is filled with
 * `raised` stock. A tab with a `to` is a route link (settings sections); one
 * without is a local view switch and renders a toggle button, so both read as
 * the same control without a second set of classes.
 *
 * Pass `linkComponent` where the app's own link component is required (for
 * example NuxtLink). Without it, tabs resolve the globally registered
 * RouterLink, so the package carries no router dependency of its own.
 */
const props = withDefaults(
  defineProps<{
    tabs: ConsoleTab[]
    active: string
    /** Accessible name for the strip, e.g. "Settings sections". */
    label: string
    /** Drop the strip's bottom margin when the caller spaces it itself. */
    flush?: boolean
    /** Component used for tabs that carry `to`. */
    linkComponent?: Component
  }>(),
  { flush: false },
)

// Resolved during setup against the host app's global registrations
// (vue-router installs RouterLink there; Nuxt does the same).
const routerLink = resolveComponent('RouterLink')
const link = computed(() => props.linkComponent ?? (routerLink as Component))

const emit = defineEmits<{ select: [key: string] }>()

const root = ref<HTMLElement | null>(null)

const tabClass = (current: boolean) =>
  current
    ? 'bg-raised font-semibold text-base-content shadow-[0_1px_2px_rgb(0_0_0_/_0.06)]'
    : 'font-medium text-faint hover:text-base-content'

/**
 * The strip scrolls instead of wrapping once the tabs are wider than the card,
 * which on a narrow viewport would leave the current tab past the right edge:
 * the page would open showing no tab that names where you are. Reveal it when
 * the strip mounts, whenever the selection moves, and when the strip resizes
 * (a window narrowed under a selection that used to fit).
 */
function revealActive() {
  const nav = root.value
  if (!nav) return
  const current = nav.querySelector<HTMLElement>('[aria-current="page"], [aria-pressed="true"]')
  if (!current) return
  const strip = nav.getBoundingClientRect()
  const tab = current.getBoundingClientRect()
  if (tab.left < strip.left) nav.scrollLeft -= strip.left - tab.left
  else if (tab.right > strip.right) nav.scrollLeft += tab.right - strip.right
}

// The observer is created on mount because the server has no ResizeObserver.
let resize: ResizeObserver | null = null

onMounted(() => {
  revealActive()
  if (!root.value || typeof ResizeObserver === 'undefined') return
  resize = new ResizeObserver(revealActive)
  resize.observe(root.value)
})

watch(
  () => props.active,
  () => nextTick(revealActive),
)

onBeforeUnmount(() => resize?.disconnect())
</script>

<template>
  <nav
    ref="root"
    class="flex w-fit max-w-full gap-0.5 overflow-x-auto rounded-card bg-base-200/60 p-1 scrollbar-none"
    :class="flush ? '' : 'mb-6'"
    :aria-label="label"
  >
    <template v-for="tab in tabs" :key="tab.key">
      <component
        :is="link"
        v-if="tab.to"
        :to="tab.to"
        class="whitespace-nowrap rounded-control px-3.5 py-1.5 text-2xs tracking-[0.02em] transition-colors"
        :class="tabClass(active === tab.key)"
        :aria-current="active === tab.key ? 'page' : undefined"
      >
        {{ tab.label }}
      </component>
      <button
        v-else
        type="button"
        class="whitespace-nowrap rounded-control px-3.5 py-1.5 text-2xs tracking-[0.02em] transition-colors"
        :class="tabClass(active === tab.key)"
        :aria-pressed="active === tab.key"
        @click="emit('select', tab.key)"
      >
        {{ tab.label }}
      </button>
    </template>
  </nav>
</template>
