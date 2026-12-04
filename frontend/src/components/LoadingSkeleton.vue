<!-- Animated placeholder block shown while async page data loads. -->
<script setup lang="ts">
withDefaults(
  defineProps<{
    /** Number of skeleton lines to render. */
    lines?: number
  }>(),
  {
    lines: 4,
  },
)
</script>

<template>
  <div class="space-y-3" role="status" aria-label="Loading">
    <div
      v-for="idx in lines"
      :key="idx"
      class="h-10 w-full animate-pulse rounded-lg bg-slate-200"
    />
    <span class="sr-only">Loading content...</span>
  </div>
</template>
