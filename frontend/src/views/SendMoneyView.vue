<!-- Customer transfer form view with strict amount validation, balance hint, and confirmation summary. -->
<script setup lang="ts">
import { computed, onMounted, reactive, ref, useId, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { getDashboard } from '@/api/account'
import { listBeneficiaries } from '@/api/beneficiaries'
import { ApiError } from '@/api/http'
import { createTransfer } from '@/api/transactions'
import type { Beneficiary, DashboardResponse, Transaction } from '@/api/types'
import AppShell from '@/components/AppShell.vue'
import BaseButton from '@/components/BaseButton.vue'
import BaseInput from '@/components/BaseInput.vue'
import InlineAlert from '@/components/InlineAlert.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import { exceedsBalance, formatMoney, validateAmount } from '@/utils/money'

const MAX_NOTE_LENGTH = 255

const loading = ref(true)
const loadError = ref<string | null>(null)
const dashboard = ref<DashboardResponse | null>(null)
const beneficiaries = ref<Beneficiary[]>([])

const beneficiaryId = ref('')
const amount = ref('')
const note = ref('')

const submitting = ref(false)
const submitError = ref<string | null>(null)
const fieldErrors = reactive<{
  beneficiaryId: string | null
  amount: string | null
  note: string | null
}>({
  beneficiaryId: null,
  amount: null,
  note: null,
})

const completedTx = ref<Transaction | null>(null)
const refreshedBalance = ref<string | null>(null)

const selectId = useId()
const selectErrId = `${selectId}-error`
const noteId = useId()
const noteErrId = `${noteId}-error`

const balanceHint = computed(() => {
  if (!dashboard.value) return false
  if (validateAmount(amount.value) !== null) return false
  return exceedsBalance(amount.value, dashboard.value.balance)
})

const noteLength = computed(() => note.value.trim().length)

// Clear stale field errors as soon as the user edits the corresponding input so
// early hints (such as exceeding balance) appear immediately.
watch(amount, () => {
  fieldErrors.amount = null
})
watch(beneficiaryId, () => {
  fieldErrors.beneficiaryId = null
})
watch(note, () => {
  fieldErrors.note = null
})

async function loadPrerequisites(): Promise<void> {
  loading.value = true
  loadError.value = null
  try {
    const [dashData, benList] = await Promise.all([getDashboard(), listBeneficiaries()])
    dashboard.value = dashData
    beneficiaries.value = benList
    if (benList.length > 0 && !beneficiaryId.value) {
      beneficiaryId.value = benList[0]?.id ?? ''
    }
  } catch (err) {
    loadError.value =
      err instanceof ApiError ? err.message : 'Unable to load transfer prerequisites.'
  } finally {
    loading.value = false
  }
}

function validateForm(): boolean {
  fieldErrors.beneficiaryId = null
  fieldErrors.amount = null
  fieldErrors.note = null

  if (!beneficiaryId.value) {
    fieldErrors.beneficiaryId = 'Please choose a beneficiary.'
  }

  fieldErrors.amount = validateAmount(amount.value)

  if (noteLength.value > MAX_NOTE_LENGTH) {
    fieldErrors.note = `Note must be at most ${MAX_NOTE_LENGTH} characters.`
  }

  return !fieldErrors.beneficiaryId && !fieldErrors.amount && !fieldErrors.note
}

async function handleSubmit(): Promise<void> {
  // Guard against double submission while a transfer request is already in flight.
  if (submitting.value) return
  submitError.value = null

  if (!validateForm()) {
    return
  }

  submitting.value = true
  try {
    const trimmedNote = note.value.trim()
    const created = await createTransfer({
      beneficiaryId: beneficiaryId.value,
      amount: amount.value,
      ...(trimmedNote ? { note: trimmedNote } : {}),
    })
    completedTx.value = created

    try {
      const updated = await getDashboard()
      dashboard.value = updated
      refreshedBalance.value = updated.balance
    } catch {
      refreshedBalance.value = null
    }
  } catch (err) {
    if (err instanceof ApiError) {
      if (err.code === 'INSUFFICIENT_FUNDS') {
        submitError.value = 'Insufficient funds in your account for this transfer amount.'
      } else {
        const mapped = err.fieldErrorsMap()
        fieldErrors.beneficiaryId = mapped.beneficiaryId ?? null
        fieldErrors.amount = mapped.amount ?? null
        fieldErrors.note = mapped.note ?? null
        if (err.details.length === 0 || (!mapped.beneficiaryId && !mapped.amount && !mapped.note)) {
          submitError.value = err.message
        }
      }
    } else {
      submitError.value = 'Unable to submit transfer. Please try again.'
    }
  } finally {
    submitting.value = false
  }
}

function resetForAnother(): void {
  completedTx.value = null
  refreshedBalance.value = null
  amount.value = ''
  note.value = ''
  submitError.value = null
  fieldErrors.beneficiaryId = null
  fieldErrors.amount = null
  fieldErrors.note = null
}

onMounted(() => {
  void loadPrerequisites()
})
</script>

<template>
  <AppShell>
    <div class="mx-auto max-w-xl space-y-6">
      <div>
        <h1 class="text-2xl font-bold text-slate-900">Send money</h1>
        <p class="text-sm text-slate-600">Transfer NPR to one of your saved beneficiaries.</p>
      </div>

      <LoadingSkeleton v-if="loading" :lines="4" />

      <InlineAlert
        v-else-if="loadError"
        variant="error"
        :message="loadError"
        retry-label="Retry"
        @retry="loadPrerequisites"
      />

      <section
        v-else-if="beneficiaries.length === 0"
        class="rounded-xl border border-slate-200 bg-white p-8 text-center shadow-sm"
      >
        <h2 class="text-base font-semibold text-slate-900">No beneficiaries available</h2>
        <p class="mt-1 text-sm text-slate-600">
          Add at least one saved beneficiary before sending a transfer.
        </p>
        <RouterLink
          to="/beneficiaries"
          class="mt-5 inline-flex items-center justify-center rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white hover:bg-indigo-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600"
        >
          Add a beneficiary
        </RouterLink>
      </section>

      <section
        v-else-if="completedTx"
        class="rounded-xl border border-emerald-200 bg-white p-6 shadow-sm"
        aria-live="polite"
      >
        <p class="text-xs font-semibold uppercase tracking-wider text-emerald-700">
          Transfer completed
        </p>
        <h2 class="mt-1 text-xl font-bold text-slate-900">
          {{ formatMoney(completedTx.amount, dashboard?.currency ?? 'NPR') }} sent to
          {{ completedTx.beneficiaryName }}
        </h2>

        <dl class="mt-4 divide-y divide-slate-100 text-sm">
          <div class="flex justify-between py-2">
            <dt class="text-slate-500">Reference</dt>
            <dd class="font-mono font-semibold text-slate-900">{{ completedTx.reference }}</dd>
          </div>
          <div class="flex justify-between py-2">
            <dt class="text-slate-500">Recipient account</dt>
            <dd class="font-mono text-slate-800">{{ completedTx.beneficiaryAccountNumber }}</dd>
          </div>
          <div v-if="refreshedBalance !== null" class="flex justify-between py-2">
            <dt class="text-slate-500">Updated balance</dt>
            <dd class="font-semibold text-slate-900">
              {{ formatMoney(refreshedBalance, dashboard?.currency ?? 'NPR') }}
            </dd>
          </div>
        </dl>

        <div class="mt-6 flex flex-wrap gap-3">
          <RouterLink
            to="/dashboard"
            class="inline-flex items-center justify-center rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white hover:bg-indigo-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600"
          >
            Back to dashboard
          </RouterLink>
          <RouterLink
            to="/history"
            class="inline-flex items-center justify-center rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-800 hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-700"
          >
            View history
          </RouterLink>
          <BaseButton variant="ghost" @click="resetForAnother">Send another</BaseButton>
        </div>
      </section>

      <section v-else class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
        <div
          v-if="dashboard"
          class="mb-5 flex items-center justify-between rounded-lg bg-slate-50 px-4 py-3 text-sm"
        >
          <span class="text-slate-600">Available balance</span>
          <span class="font-semibold text-slate-900">
            {{ formatMoney(dashboard.balance, dashboard.currency) }}
          </span>
        </div>

        <div class="space-y-4">
          <InlineAlert v-if="submitError" variant="error" :message="submitError" />

          <form class="space-y-4" novalidate @submit.prevent="handleSubmit">
            <div class="space-y-1.5">
              <label :for="selectId" class="block text-sm font-medium text-slate-800">
                Beneficiary <span class="text-rose-600" aria-hidden="true">*</span>
              </label>
              <select
                :id="selectId"
                v-model="beneficiaryId"
                :disabled="submitting"
                :aria-invalid="Boolean(fieldErrors.beneficiaryId) || undefined"
                :aria-describedby="fieldErrors.beneficiaryId ? selectErrId : undefined"
                class="block w-full rounded-lg border bg-white px-3 py-2 text-sm text-slate-900 focus-visible:outline-2 focus-visible:outline-offset-0 disabled:bg-slate-100"
                :class="
                  fieldErrors.beneficiaryId
                    ? 'border-rose-500 focus-visible:outline-rose-600'
                    : 'border-slate-300 focus-visible:outline-indigo-600'
                "
              >
                <option v-for="b in beneficiaries" :key="b.id" :value="b.id">
                  {{ b.name }} ({{ b.bankName }} - {{ b.accountNumber }})
                </option>
              </select>
              <p
                v-if="fieldErrors.beneficiaryId"
                :id="selectErrId"
                aria-live="polite"
                class="text-xs font-medium text-rose-600"
              >
                {{ fieldErrors.beneficiaryId }}
              </p>
            </div>

            <div class="space-y-1.5">
              <BaseInput
                id="send-amount"
                v-model="amount"
                label="Amount (NPR)"
                inputmode="decimal"
                placeholder="1250.50"
                hint="Up to 1,000,000.00 NPR with at most 2 decimal places"
                :error="fieldErrors.amount"
                :disabled="submitting"
                required
              />
              <p
                v-if="balanceHint && !fieldErrors.amount"
                role="status"
                aria-live="polite"
                class="text-xs font-medium text-amber-700"
              >
                This amount exceeds your available balance.
              </p>
            </div>

            <div class="space-y-1.5">
              <div class="flex items-center justify-between">
                <label :for="noteId" class="block text-sm font-medium text-slate-800">
                  Note (optional)
                </label>
                <span class="text-xs text-slate-500">{{ noteLength }} / {{ MAX_NOTE_LENGTH }}</span>
              </div>
              <textarea
                :id="noteId"
                v-model="note"
                rows="3"
                placeholder="Payment note"
                :disabled="submitting"
                :aria-invalid="Boolean(fieldErrors.note) || undefined"
                :aria-describedby="fieldErrors.note ? noteErrId : undefined"
                class="block w-full rounded-lg border bg-white px-3 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus-visible:outline-2 focus-visible:outline-offset-0 disabled:bg-slate-100"
                :class="
                  fieldErrors.note
                    ? 'border-rose-500 focus-visible:outline-rose-600'
                    : 'border-slate-300 focus-visible:outline-indigo-600'
                "
              />
              <p
                v-if="fieldErrors.note"
                :id="noteErrId"
                aria-live="polite"
                class="text-xs font-medium text-rose-600"
              >
                {{ fieldErrors.note }}
              </p>
            </div>

            <BaseButton type="submit" variant="primary" :loading="submitting" block>
              {{ submitting ? 'Sending...' : 'Send transfer' }}
            </BaseButton>
          </form>
        </div>
      </section>
    </div>
  </AppShell>
</template>
