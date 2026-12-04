<!-- Compact status pill rendering transaction lifecycle states consistently. -->
<script setup lang="ts">
import { computed } from 'vue'
import type { TransactionStatus } from '@/api/types'

const props = defineProps<{
  /** Transaction status returned by account-service. */
  status: TransactionStatus
}>()

const badgeClasses = computed(() => {
  switch (props.status) {
    case 'completed':
      return 'bg-emerald-50 text-emerald-700 ring-emerald-600/20'
    case 'flagged':
      return 'bg-amber-50 text-amber-800 ring-amber-600/20'
    case 'approved':
      return 'bg-sky-50 text-sky-700 ring-sky-600/20'
    default:
      return 'bg-slate-100 text-slate-700 ring-slate-500/20'
  }
})
</script>

<template>
  <span
    class="inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium capitalize ring-1 ring-inset"
    :class="badgeClasses"
  >
    {{ status }}
  </span>
</template>
