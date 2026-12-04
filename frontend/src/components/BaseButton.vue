<!-- Shared accessible button supporting visual variants and loading disabled states. -->
<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{
    /** Visual button style variant. */
    variant?: 'primary' | 'secondary' | 'danger' | 'ghost'
    /** Native button type attribute. */
    type?: 'button' | 'submit' | 'reset'
    /** Disables clicks and shows loading feedback to prevent double submission. */
    loading?: boolean
    /** Disables user interaction. */
    disabled?: boolean
    /** Optional full-width layout on mobile or forms. */
    block?: boolean
  }>(),
  {
    variant: 'primary',
    type: 'button',
    loading: false,
    disabled: false,
    block: false,
  },
)

const variantClasses = computed(() => {
  switch (props.variant) {
    case 'secondary':
      return 'border border-slate-300 bg-white text-slate-800 hover:bg-slate-50 focus-visible:outline-slate-700'
    case 'danger':
      return 'bg-rose-600 text-white hover:bg-rose-700 focus-visible:outline-rose-600'
    case 'ghost':
      return 'text-slate-700 hover:bg-slate-100 focus-visible:outline-slate-700'
    default:
      return 'bg-indigo-600 text-white hover:bg-indigo-700 focus-visible:outline-indigo-600'
  }
})
</script>

<template>
  <button
    :type="type"
    :disabled="disabled || loading"
    :aria-busy="loading || undefined"
    class="inline-flex items-center justify-center gap-2 rounded-lg px-4 py-2 text-sm font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 disabled:cursor-not-allowed disabled:opacity-60"
    :class="[variantClasses, block ? 'w-full' : '']"
  >
    <span
      v-if="loading"
      aria-hidden="true"
      class="h-4 w-4 animate-spin rounded-full border-2 border-current border-t-transparent"
    />
    <slot />
  </button>
</template>
