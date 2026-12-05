<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'

/**
 * Text-based confuse spinner matching Solian's `ConfuseSpinner` widget.
 * Cycles whitespace-separated faces (default `0.o` -> `o.0`) at `speed`
 * frames per second.
 */
const props = withDefaults(
  defineProps<{
    /** Whitespace-separated frames to cycle through. */
    text?: string
    /** Frames per second (clamped to a 50ms minimum interval). */
    speed?: number
    /** Box width and height when not inline. */
    size?: string
    /** Font size for the spinner text. */
    fontSize?: string
    /** Letter spacing for the spinner text. */
    letterSpacing?: string
    /** Cycle direction. */
    direction?: 'normal' | 'reverse'
    /** Pause animation on the current frame. */
    paused?: boolean
    /** Render inline without the square bounding box. */
    inline?: boolean
    /** Accessible status label (omitted when decorative). */
    label?: string
  }>(),
  {
    text: '0.o o.0',
    speed: 5,
    size: '3rem',
    fontSize: '1.25rem',
    letterSpacing: '0.1em',
    direction: 'normal',
    paused: false,
    inline: false,
    label: '',
  },
)

const patterns = computed(() => {
  const parts = props.text
    .split(/\s+/)
    .map((part) => part.trim())
    .filter(Boolean)
  return parts.length > 0 ? parts : ['0.o']
})

const currentIndex = ref(0)
let timer: number | undefined

const currentFrame = computed(() => patterns.value[currentIndex.value] ?? '0.o')

function reducedMotion(): boolean {
  return (
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  )
}

function stop() {
  if (timer !== undefined) {
    window.clearInterval(timer)
    timer = undefined
  }
}

function start() {
  stop()
  if (props.paused || patterns.value.length <= 1 || reducedMotion()) return
  const safeSpeed = props.speed > 0 ? props.speed : 5
  const intervalMs = Math.max(50, Math.round(1000 / safeSpeed))
  timer = window.setInterval(() => {
    const len = patterns.value.length
    if (len <= 1) return
    currentIndex.value =
      props.direction === 'reverse'
        ? (currentIndex.value - 1 + len) % len
        : (currentIndex.value + 1) % len
  }, intervalMs)
}

watch(
  () => props.text,
  () => {
    currentIndex.value = 0
    start()
  },
)

watch(
  () => [props.speed, props.direction, props.paused] as const,
  () => start(),
)

onMounted(start)
onBeforeUnmount(stop)
</script>

<template>
  <span
    :class="
      inline
        ? 'inline-flex items-center justify-center font-mono select-none leading-none'
        : 'inline-flex items-center justify-center font-mono select-none leading-none'
    "
    :style="
      inline
        ? { fontSize, letterSpacing }
        : { width: size, height: size, fontSize, letterSpacing }
    "
    :role="label ? 'status' : undefined"
    :aria-label="label || undefined"
    :aria-hidden="label ? undefined : 'true'"
  >
    {{ currentFrame }}
  </span>
</template>
