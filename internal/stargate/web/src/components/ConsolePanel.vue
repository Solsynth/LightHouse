<script setup lang="ts">
import type { Component } from 'vue'

/**
 * A grouped region of a page: a tonal plate with a caption, a body, and an
 * optional footer. Separation comes from the surface tone and the space
 * around it, never from a rule or border.
 *
 * A section may open with a tinted glyph tile. That is the console's version
 * of Solian's settings header: the icon names the object, the title stays
 * quiet, and the eye can find the section without reading every label.
 */
withDefaults(
  defineProps<{
    title?: string
    description?: string
    note?: string
    icon?: Component
    tone?: 'default' | 'danger'
    flush?: boolean
  }>(),
  {
    title: '',
    description: '',
    note: undefined,
    icon: undefined,
    tone: 'default',
    flush: false,
  },
)
</script>

<template>
  <section
    class="overflow-hidden rounded-card"
    :class="tone === 'danger' ? 'bg-error/8' : 'bg-base-200/50'"
  >
    <header
      v-if="title || description || note || $slots.header"
      class="flex gap-3 px-5 pb-1 pt-5 sm:px-6"
      :class="description ? 'items-start' : 'items-center'"
    >
      <span
        v-if="icon"
        class="icon-tile"
        :class="tone === 'danger' ? 'icon-tile-error' : 'icon-tile-primary'"
      >
        <component :is="icon" aria-hidden="true" />
      </span>
      <div class="min-w-0 flex-1">
        <h2 v-if="title" class="text-[13px] font-semibold leading-snug text-base-content">
          {{ title }}
        </h2>
        <p v-if="description" class="mt-0.5 text-2xs leading-relaxed text-faint">
          {{ description }}
        </p>
      </div>
      <span v-if="note" class="text-2xs tabular-nums text-faint" :class="description ? 'pt-0.5' : ''">{{ note }}</span>
      <slot name="header" />
    </header>
    <div :class="flush ? '' : 'px-5 pb-5 pt-3 sm:px-6'">
      <slot />
    </div>
    <footer v-if="$slots.footer" class="bg-base-200/40 px-5 py-3 sm:px-6">
      <slot name="footer" />
    </footer>
  </section>
</template>
