<script setup lang="ts">
import { useSlots, type Component } from 'vue'

/**
 * A grouped region of a page: a tonal plate with a caption, an optional
 * description and icon, a body, and an optional footer. Separation comes from
 * the surface tone and the space around it, never from a rule inside the body;
 * a table that reaches the panel edge closes itself with its own header rule
 * (`.table-bleed`).
 *
 * `flush` drops the body inset so a full-bleed list can meet the card edge
 * while the header keeps the panel rhythm.
 */
withDefaults(
  defineProps<{
    title?: string
    /** One line of context under the title, in the faint tone. */
    description?: string
    /** Right-aligned count or metadata beside the title. */
    note?: string
    /** Optional glyph tile opening the header. */
    icon?: Component
    tone?: 'default' | 'danger'
    /** Remove the body's inset. */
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

const slots = useSlots()
</script>

<template>
  <section
    class="overflow-hidden rounded-card"
    :class="tone === 'danger' ? 'bg-error/8' : 'bg-base-200/50'"
  >
    <header
      v-if="title || description || note || slots.header"
      class="flex flex-wrap items-start justify-between gap-x-3 gap-y-1 px-6 pb-1.5 pt-5"
    >
      <div class="flex min-w-0 flex-1 items-start gap-3">
        <span
          v-if="icon"
          class="icon-tile"
          :class="tone === 'danger' ? 'icon-tile-error' : 'icon-tile-primary'"
        >
          <component :is="icon" aria-hidden="true" />
        </span>
        <div class="min-w-0 flex-1">
          <h2
            v-if="title"
            class="text-2xs font-semibold uppercase tracking-[0.16em] text-dim"
          >
            {{ title }}
          </h2>
          <p v-if="description" class="mt-1 text-2xs leading-relaxed text-faint">
            {{ description }}
          </p>
        </div>
      </div>
      <span v-if="note" class="shrink-0 text-2xs tabular-nums text-faint">{{ note }}</span>
      <slot name="header" />
    </header>
    <div
      :class="
        flush
          ? title || description || note || slots.header
            ? 'pb-4'
            : ''
          : 'px-6 py-5'
      "
    >
      <slot />
    </div>
    <footer v-if="slots.footer" class="px-6 pb-4 pt-1">
      <slot name="footer" />
    </footer>
  </section>
</template>
