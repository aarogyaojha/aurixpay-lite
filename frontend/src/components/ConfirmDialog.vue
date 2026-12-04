<!-- Accessible modal confirmation dialog for destructive actions like deleting a beneficiary. -->
<script setup lang="ts">
import { onBeforeUnmount, onMounted, useId } from 'vue'
import BaseButton from './BaseButton.vue'

const props = withDefaults(
  defineProps<{
    /** Controls dialog visibility. */
    open: boolean
    /** Dialog title. */
    title: string
    /** Confirmation description shown to the user. */
    message: string
    /** Confirm button label. */
    confirmLabel?: string
    /** Disables buttons while the async action is in flight. */
    loading?: boolean
  }>(),
  {
    confirmLabel: 'Confirm',
    loading: false,
  },
)

const emit = defineEmits<{
  /** Emitted when the user confirms the action. */
  (e: 'confirm'): void
  /** Emitted when the user cancels or presses Escape. */
  (e: 'cancel'): void
}>()

const titleId = useId()

function handleKeydown(event: KeyboardEvent): void {
  if (props.open && !props.loading && event.key === 'Escape') {
    emit('cancel')
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleKeydown)
})
</script>

<template>
  <div
    v-if="open"
    role="dialog"
    aria-modal="true"
    :aria-labelledby="titleId"
    class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4"
    @click.self="!loading && emit('cancel')"
  >
    <div class="w-full max-w-sm rounded-xl border border-slate-200 bg-white p-6 shadow-lg">
      <h2 :id="titleId" class="text-lg font-semibold text-slate-900">
        {{ title }}
      </h2>
      <p class="mt-2 text-sm text-slate-600">
        {{ message }}
      </p>
      <div class="mt-6 flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
        <BaseButton variant="secondary" :disabled="loading" @click="emit('cancel')">
          Cancel
        </BaseButton>
        <BaseButton variant="danger" :loading="loading" @click="emit('confirm')">
          {{ confirmLabel }}
        </BaseButton>
      </div>
    </div>
  </div>
</template>
