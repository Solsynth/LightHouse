<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'

import type { Tab } from '@/components/tab'

/**
 * The console's boxed tab strip: 1 px border, hairline dividers, the active tab
 * filled with `base-300`. A tab with a `to` is a route link (the settings
 * sections); one without is a local view switch and renders a toggle button,
 * so both read as the same control without a second set of classes.
 */
const props = defineProps<{
  tabs: Tab[]
  active: string
  label: string
  flush?: boolean
  full?: boolean
}>()

const emit = defineEmits<{ select: [key: string] }>()

const root = ref<HTMLElement | null>(null)

const tabClass = (current: boolean) =>
  current ? 'bg-base-300 text-base-content' : 'text-faint hover:bg-base-300/50 hover:text-dim'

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

onMounted(revealActive)
watch(
  () => props.active,
  () => nextTick(revealActive),
)
// A strip that fit on a wide window can start overflowing when the window
// narrows, pushing the current tab out of view without the selection changing.
const resize = new ResizeObserver(revealActive)
onMounted(() => {
  if (root.value) resize.observe(root.value)
})
onBeforeUnmount(() => resize.disconnect())
</script>

<template>
  <nav
    ref="root"
    :class="[
      flush ? '' : 'mb-7',
      full ? 'w-full' : 'w-fit max-w-full',
      'flex gap-0.5 overflow-x-auto rounded-card bg-base-200/60 p-1 scrollbar-none',
    ]"
    :aria-label="label"
  >
    <template v-for="tab in tabs" :key="tab.key">
      <RouterLink
        v-if="tab.to"
        :to="tab.to"
        class="inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-control px-3.5 py-1.5 text-2xs tracking-[0.02em] transition-colors"
        :class="[tabClass(active === tab.key), full ? 'flex-1' : '']"
        :aria-current="active === tab.key ? 'page' : undefined"
      >
        <component :is="tab.icon" v-if="tab.icon" class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
        <span>{{ tab.label }}</span>
      </RouterLink>
      <button
        v-else
        type="button"
        class="inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-control px-3.5 py-1.5 text-2xs tracking-[0.02em] transition-colors"
        :class="[tabClass(active === tab.key), full ? 'flex-1' : '']"
        :aria-pressed="active === tab.key"
        @click="emit('select', tab.key)"
      >
        <component :is="tab.icon" v-if="tab.icon" class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
        <span>{{ tab.label }}</span>
      </button>
    </template>
  </nav>
</template>
