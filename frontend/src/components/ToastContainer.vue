<!-- Floating toast container rendering transient notifications from useToast. -->
<script setup lang="ts">
import { useToast } from '@/composables/useToast'

const { toasts, dismiss } = useToast()

function variantClasses(variant: 'success' | 'error' | 'info'): string {
  switch (variant) {
    case 'success':
      return 'border-emerald-200 bg-emerald-50 text-emerald-900'
    case 'error':
      return 'border-rose-200 bg-rose-50 text-rose-900'
    default:
      return 'border-slate-200 bg-white text-slate-900'
  }
}
</script>

<template>
  <div
    aria-live="polite"
    class="pointer-events-none fixed right-4 bottom-4 z-40 flex w-full max-w-xs flex-col gap-2"
  >
    <div
      v-for="toast in toasts"
      :key="toast.id"
      class="pointer-events-auto flex items-start justify-between gap-3 rounded-lg border px-4 py-3 text-sm shadow-md"
      :class="variantClasses(toast.variant)"
    >
      <span>{{ toast.message }}</span>
      <button
        type="button"
        aria-label="Dismiss notification"
        class="shrink-0 rounded px-1 text-xs font-semibold opacity-70 hover:opacity-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-current"
        @click="dismiss(toast.id)"
      >
        x
      </button>
    </div>
  </div>
</template>
