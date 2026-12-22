<script setup lang="ts">
import { WarningAlt16 } from '@carbon/icons-vue'
import { onBeforeUnmount, onMounted, ref } from 'vue'

/**
 * The one confirmation surface. A destructive action states what it destroys
 * in the body and repeats the verb on the button, so the two never disagree.
 *
 * The dialog uses the native `<dialog>` element so the browser provides the
 * top layer, focus containment and Escape handling. The caller owns the open
 * state by mounting and unmounting the component.
 */
const props = withDefaults(
  defineProps<{
    title: string
    body: string
    /** Verb for the confirming button; keep it identical to the action label. */
    action: string
    tone?: 'error' | 'neutral'
    busy?: boolean
    /** Localized label for the dismissing button. */
    cancelLabel?: string
    /** Localized label shown while `busy` is true. */
    workingLabel?: string
  }>(),
  {
    tone: 'neutral',
    busy: false,
    cancelLabel: 'Cancel',
    workingLabel: 'Working…',
  },
)

const emit = defineEmits<{ confirm: []; cancel: [] }>()

const dialog = ref<HTMLDialogElement | null>(null)

onMounted(() => {
  const el = dialog.value
  if (!el) return
  // jsdom and old browsers do not implement showModal; the `open` attribute
  // and daisyUI's `.modal-open` still render the dialog in place.
  if (typeof el.showModal === 'function') {
    if (!el.open) el.showModal()
  } else {
    el.setAttribute('open', '')
  }
})

onBeforeUnmount(() => {
  const el = dialog.value
  if (el && el.open && typeof el.close === 'function') el.close()
})

function cancel() {
  if (!props.busy) emit('cancel')
}
</script>

<template>
  <dialog
    ref="dialog"
    class="modal modal-open"
    aria-modal="true"
    :aria-label="title"
    @cancel.prevent="cancel"
    @click.self="cancel"
  >
    <div class="modal-box sheet max-w-sm overflow-hidden p-0">
      <div class="px-6 py-5">
        <h2 class="flex items-center gap-2 text-sm font-semibold text-base-content">
          <WarningAlt16 v-if="tone === 'error'" class="shrink-0 text-error" aria-hidden="true" />
          {{ title }}
        </h2>
        <p class="voice mt-2">{{ body }}</p>
      </div>
      <footer class="flex items-center justify-end gap-2 bg-base-200/50 px-5 py-3">
        <button
          type="button"
          class="btn btn-quiet btn-xs"
          :disabled="busy"
          @click="emit('cancel')"
        >
          {{ cancelLabel }}
        </button>
        <button
          type="button"
          class="btn btn-xs"
          :class="tone === 'error' ? 'btn-error' : 'btn-primary'"
          :disabled="busy"
          @click="emit('confirm')"
        >
          {{ busy ? workingLabel : action }}
        </button>
      </footer>
    </div>
  </dialog>
</template>
