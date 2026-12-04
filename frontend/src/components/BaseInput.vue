<!-- Accessible labeled text input with inline validation error messaging. -->
<script setup lang="ts">
import { computed, useId } from 'vue'

const props = withDefaults(
  defineProps<{
    /** Bound input value. */
    modelValue: string
    /** Visible field label bound via for/id. */
    label: string
    /** Input type (text, email, password, etc.). */
    type?: string
    /** Input placeholder text. */
    placeholder?: string
    /** Field-level validation or server error message. */
    error?: string | null
    /** Optional helper hint displayed under the input when no error is shown. */
    hint?: string | null
    /** Native autocomplete hint. */
    autocomplete?: string
    /** Native inputmode hint (for example decimal or numeric). */
    inputmode?: 'text' | 'decimal' | 'numeric' | 'email'
    /** Maximum character length if bounded. */
    maxlength?: number
    /** Marks field as required. */
    required?: boolean
    /** Disables input editing. */
    disabled?: boolean
    /** Optional explicit id; defaults to a unique component id. */
    id?: string
  }>(),
  {
    type: 'text',
    placeholder: '',
    error: null,
    hint: null,
    autocomplete: undefined,
    inputmode: undefined,
    maxlength: undefined,
    required: false,
    disabled: false,
    id: undefined,
  },
)

const emit = defineEmits<{
  /** Emitted when the user updates the input text. */
  (e: 'update:modelValue', value: string): void
}>()

const generatedId = useId()
const inputId = computed(() => props.id ?? generatedId)
const errorId = computed(() => `${inputId.value}-error`)
const hintId = computed(() => `${inputId.value}-hint`)

function onInput(event: Event): void {
  const target = event.target as HTMLInputElement
  emit('update:modelValue', target.value)
}
</script>

<template>
  <div class="space-y-1.5">
    <label :for="inputId" class="block text-sm font-medium text-slate-800">
      {{ label }}
      <span v-if="required" class="text-rose-600" aria-hidden="true">*</span>
    </label>
    <input
      :id="inputId"
      :type="type"
      :value="modelValue"
      :placeholder="placeholder"
      :autocomplete="autocomplete"
      :inputmode="inputmode"
      :maxlength="maxlength"
      :required="required"
      :disabled="disabled"
      :aria-invalid="Boolean(error) || undefined"
      :aria-describedby="error ? errorId : hint ? hintId : undefined"
      class="block w-full rounded-lg border bg-white px-3 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus-visible:outline-2 focus-visible:outline-offset-0 disabled:bg-slate-100 disabled:text-slate-500"
      :class="
        error
          ? 'border-rose-500 focus-visible:outline-rose-600'
          : 'border-slate-300 focus-visible:outline-indigo-600'
      "
      @input="onInput"
    />
    <p v-if="error" :id="errorId" aria-live="polite" class="text-xs font-medium text-rose-600">
      {{ error }}
    </p>
    <p v-else-if="hint" :id="hintId" class="text-xs text-slate-500">
      {{ hint }}
    </p>
  </div>
</template>
