<!-- Inline alert banner with aria-live announcements and an optional retry action. -->
<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{
    /** Alert severity variant. */
    variant?: 'error' | 'success' | 'info' | 'warning'
    /** Alert body message. */
    message: string
    /** Optional short heading displayed above the message. */
    title?: string | null
    /** Optional retry button label when an action can be retried. */
    retryLabel?: string | null
  }>(),
  {
    variant: 'error',
    title: null,
    retryLabel: null,
  },
)

const emit = defineEmits<{
  /** Emitted when the user activates the optional retry button. */
  (e: 'retry'): void
}>()

const containerClasses = computed(() => {
  switch (props.variant) {
    case 'success':
      return 'border-emerald-200 bg-emerald-50 text-emerald-900'
    case 'warning':
      return 'border-amber-200 bg-amber-50 text-amber-900'
    case 'info':
      return 'border-indigo-200 bg-indigo-50 text-indigo-900'
    default:
      return 'border-rose-200 bg-rose-50 text-rose-900'
  }
})
</script>

<template>
  <div
    :role="variant === 'error' ? 'alert' : 'status'"
    aria-live="polite"
    class="flex flex-col gap-3 rounded-lg border px-4 py-3 text-sm sm:flex-row sm:items-center sm:justify-between"
    :class="containerClasses"
  >
    <div>
      <p v-if="title" class="font-semibold">{{ title }}</p>
      <p>{{ message }}</p>
    </div>
    <button
      v-if="retryLabel"
      type="button"
      class="shrink-0 self-start rounded-md border border-current/25 bg-white/80 px-3 py-1.5 text-xs font-semibold hover:bg-white focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-current sm:self-center"
      @click="emit('retry')"
    >
      {{ retryLabel }}
    </button>
  </div>
</template>
