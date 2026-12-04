<!-- Customer beneficiaries view for listing, adding, and deleting saved recipients. -->
<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { createBeneficiary, deleteBeneficiary, listBeneficiaries } from '@/api/beneficiaries'
import { ApiError } from '@/api/http'
import type { Beneficiary } from '@/api/types'
import AppShell from '@/components/AppShell.vue'
import BaseButton from '@/components/BaseButton.vue'
import BaseInput from '@/components/BaseInput.vue'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import InlineAlert from '@/components/InlineAlert.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import { useToast } from '@/composables/useToast'
import { formatLocalDateTime } from '@/utils/date'

const { show: showToast } = useToast()

const beneficiaries = ref<Beneficiary[]>([])
const loading = ref(true)
const loadError = ref<string | null>(null)

const name = ref('')
const accountNumber = ref('')
const bankName = ref('')
const creating = ref(false)
const createError = ref<string | null>(null)
const fieldErrors = reactive<{
  name: string | null
  accountNumber: string | null
  bankName: string | null
}>({
  name: null,
  accountNumber: null,
  bankName: null,
})

const pendingDelete = ref<Beneficiary | null>(null)
const deleting = ref(false)

async function loadBeneficiaries(): Promise<void> {
  loading.value = true
  loadError.value = null
  try {
    beneficiaries.value = await listBeneficiaries()
  } catch (err) {
    loadError.value =
      err instanceof ApiError ? err.message : 'Unable to load beneficiaries right now.'
  } finally {
    loading.value = false
  }
}

function validateCreateForm(): boolean {
  fieldErrors.name = null
  fieldErrors.accountNumber = null
  fieldErrors.bankName = null

  const trimmedName = name.value.trim()
  if (!trimmedName) {
    fieldErrors.name = 'Name is required.'
  } else if (trimmedName.length > 100) {
    fieldErrors.name = 'Name must be at most 100 characters.'
  }

  const trimmedAcct = accountNumber.value.trim()
  if (!trimmedAcct) {
    fieldErrors.accountNumber = 'Account number is required.'
  } else if (!/^[0-9]{8,20}$/.test(trimmedAcct)) {
    fieldErrors.accountNumber = 'Account number must be 8 to 20 digits.'
  }

  const trimmedBank = bankName.value.trim()
  if (!trimmedBank) {
    fieldErrors.bankName = 'Bank name is required.'
  } else if (trimmedBank.length > 100) {
    fieldErrors.bankName = 'Bank name must be at most 100 characters.'
  }

  return !fieldErrors.name && !fieldErrors.accountNumber && !fieldErrors.bankName
}

async function handleCreate(): Promise<void> {
  if (creating.value) return
  createError.value = null

  if (!validateCreateForm()) {
    return
  }

  creating.value = true
  try {
    const created = await createBeneficiary({
      name: name.value.trim(),
      accountNumber: accountNumber.value.trim(),
      bankName: bankName.value.trim(),
    })
    beneficiaries.value = [created, ...beneficiaries.value]
    name.value = ''
    accountNumber.value = ''
    bankName.value = ''
    showToast(`Saved ${created.name}.`, 'success')
  } catch (err) {
    if (err instanceof ApiError) {
      if (err.status === 409) {
        fieldErrors.accountNumber = err.message
      } else {
        const mapped = err.fieldErrorsMap()
        fieldErrors.name = mapped.name ?? null
        fieldErrors.accountNumber = mapped.accountNumber ?? null
        fieldErrors.bankName = mapped.bankName ?? null
        createError.value = err.details.length === 0 ? err.message : null
      }
    } else {
      createError.value = 'Unable to save beneficiary. Please try again.'
    }
  } finally {
    creating.value = false
  }
}

async function confirmDelete(): Promise<void> {
  if (!pendingDelete.value || deleting.value) return
  const target = pendingDelete.value
  deleting.value = true
  try {
    await deleteBeneficiary(target.id)
    beneficiaries.value = beneficiaries.value.filter((b) => b.id !== target.id)
    pendingDelete.value = null
    showToast(`Removed ${target.name}.`, 'success')
  } catch (err) {
    pendingDelete.value = null
    showToast(err instanceof ApiError ? err.message : 'Unable to delete beneficiary.', 'error')
  } finally {
    deleting.value = false
  }
}

onMounted(() => {
  void loadBeneficiaries()
})
</script>

<template>
  <AppShell>
    <div class="space-y-6">
      <div>
        <h1 class="text-2xl font-bold text-slate-900">Beneficiaries</h1>
        <p class="text-sm text-slate-600">Manage external bank recipients for transfers.</p>
      </div>

      <div class="grid gap-6 lg:grid-cols-3">
        <section
          class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm lg:col-span-1"
          aria-label="Add beneficiary"
        >
          <h2 class="text-base font-semibold text-slate-900">Add beneficiary</h2>

          <div class="mt-4 space-y-4">
            <InlineAlert v-if="createError" variant="error" :message="createError" />

            <form class="space-y-4" novalidate @submit.prevent="handleCreate">
              <BaseInput
                id="ben-name"
                v-model="name"
                label="Recipient name"
                placeholder="Sita Gurung"
                :maxlength="100"
                :error="fieldErrors.name"
                :disabled="creating"
                required
              />

              <BaseInput
                id="ben-account"
                v-model="accountNumber"
                label="Account number"
                inputmode="numeric"
                placeholder="100100200301"
                hint="8 to 20 numeric digits"
                :maxlength="20"
                :error="fieldErrors.accountNumber"
                :disabled="creating"
                required
              />

              <BaseInput
                id="ben-bank"
                v-model="bankName"
                label="Bank name"
                placeholder="Nabil Bank"
                :maxlength="100"
                :error="fieldErrors.bankName"
                :disabled="creating"
                required
              />

              <BaseButton type="submit" variant="primary" :loading="creating" block>
                {{ creating ? 'Saving...' : 'Save beneficiary' }}
              </BaseButton>
            </form>
          </div>
        </section>

        <section
          class="rounded-xl border border-slate-200 bg-white shadow-sm lg:col-span-2"
          aria-label="Saved beneficiaries"
        >
          <div class="border-b border-slate-200 px-6 py-4">
            <h2 class="text-base font-semibold text-slate-900">Saved recipients</h2>
          </div>

          <div v-if="loading" class="p-6">
            <LoadingSkeleton :lines="4" />
          </div>

          <div v-else-if="loadError" class="p-6">
            <InlineAlert
              variant="error"
              :message="loadError"
              retry-label="Retry"
              @retry="loadBeneficiaries"
            />
          </div>

          <div v-else-if="beneficiaries.length === 0" class="p-8 text-center">
            <p class="text-sm font-medium text-slate-800">No beneficiaries saved yet</p>
            <p class="mt-1 text-sm text-slate-500">
              Add a recipient using the form to start sending transfers.
            </p>
          </div>

          <ul v-else class="divide-y divide-slate-200">
            <li
              v-for="ben in beneficiaries"
              :key="ben.id"
              class="flex flex-col gap-3 px-6 py-4 sm:flex-row sm:items-center sm:justify-between"
            >
              <div>
                <p class="text-sm font-semibold text-slate-900">{{ ben.name }}</p>
                <p class="mt-0.5 text-xs text-slate-600">
                  {{ ben.bankName }} |
                  <span class="font-mono text-slate-800">{{ ben.accountNumber }}</span>
                </p>
                <p class="mt-0.5 text-xs text-slate-400">
                  Added {{ formatLocalDateTime(ben.createdAt) }}
                </p>
              </div>
              <BaseButton
                variant="secondary"
                class="self-start sm:self-center"
                @click="pendingDelete = ben"
              >
                Delete
              </BaseButton>
            </li>
          </ul>
        </section>
      </div>
    </div>

    <ConfirmDialog
      :open="Boolean(pendingDelete)"
      title="Delete beneficiary"
      :message="
        pendingDelete
          ? `Remove ${pendingDelete.name} (${pendingDelete.accountNumber})? Past transactions will keep their recipient snapshot.`
          : ''
      "
      confirm-label="Delete"
      :loading="deleting"
      @cancel="pendingDelete = null"
      @confirm="confirmDelete"
    />
  </AppShell>
</template>
