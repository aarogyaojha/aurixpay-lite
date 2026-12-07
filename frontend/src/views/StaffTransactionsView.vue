<!-- Staff transaction review table with filters, URL sync, and Flag/Approve actions. -->
<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '@/api/http'
import { listStaffTransactions, updateStaffTransactionStatus } from '@/api/staff'
import type { StaffHistoryPageResponse, StaffReviewStatus, TransactionStatus } from '@/api/types'
import AppShell from '@/components/AppShell.vue'
import BaseButton from '@/components/BaseButton.vue'
import InlineAlert from '@/components/InlineAlert.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { useToast } from '@/composables/useToast'
import { formatLocalDateTime } from '@/utils/date'
import { formatMoney, toMinorUnits, validateAmount } from '@/utils/money'

const ALLOWED_PAGE_SIZES = [10, 25, 50] as const

const route = useRoute()
const router = useRouter()
const toast = useToast()

const loading = ref(true)
const errorMessage = ref<string | null>(null)
const filterError = ref<string | null>(null)
const data = ref<StaffHistoryPageResponse | null>(null)
const pendingIds = ref<Record<string, boolean>>({})

const statusId = useId()
const fromId = useId()
const toId = useId()
const minAmountId = useId()
const maxAmountId = useId()
const pageSizeId = useId()

function parsePositiveInt(raw: unknown, fallback: number): number {
  if (typeof raw !== 'string') return fallback
  const n = Number.parseInt(raw, 10)
  return Number.isFinite(n) && n >= 1 ? n : fallback
}

function parseAllowedPageSize(raw: unknown): number {
  const n = parsePositiveInt(raw, 10)
  return (ALLOWED_PAGE_SIZES as readonly number[]).includes(n) ? n : 10
}

function parseStatus(raw: unknown): TransactionStatus | '' {
  if (raw === 'completed' || raw === 'flagged' || raw === 'approved') return raw
  return ''
}

function parseString(raw: unknown): string {
  return typeof raw === 'string' ? raw.trim() : ''
}

const currentPage = computed(() => parsePositiveInt(route.query.page, 1))
const currentPageSize = computed(() => parseAllowedPageSize(route.query.pageSize))
const currentStatus = computed(() => parseStatus(route.query.status))
const currentFrom = computed(() => parseString(route.query.from))
const currentTo = computed(() => parseString(route.query.to))
const currentMinAmount = computed(() => parseString(route.query.minAmount))
const currentMaxAmount = computed(() => parseString(route.query.maxAmount))

const statusInput = ref<TransactionStatus | ''>(currentStatus.value)
const fromInput = ref(currentFrom.value)
const toInput = ref(currentTo.value)
const minAmountInput = ref(currentMinAmount.value)
const maxAmountInput = ref(currentMaxAmount.value)

const totalPages = computed(() => {
  if (!data.value || data.value.total === 0) return 1
  return Math.ceil(data.value.total / currentPageSize.value)
})

async function fetchTransactions(): Promise<void> {
  loading.value = true
  errorMessage.value = null
  try {
    data.value = await listStaffTransactions({
      status: currentStatus.value,
      from: currentFrom.value,
      to: currentTo.value,
      minAmount: currentMinAmount.value,
      maxAmount: currentMaxAmount.value,
      page: currentPage.value,
      pageSize: currentPageSize.value,
    })
  } catch (err) {
    errorMessage.value =
      err instanceof ApiError ? err.message : 'Unable to load staff transactions.'
  } finally {
    loading.value = false
  }
}

function pushQuery(
  nextPage: number,
  nextPageSize: number,
  filters: {
    status: TransactionStatus | ''
    from: string
    to: string
    minAmount: string
    maxAmount: string
  },
): void {
  const query: Record<string, string> = {
    page: String(nextPage),
    pageSize: String(nextPageSize),
  }
  if (filters.status) query.status = filters.status
  if (filters.from) query.from = filters.from
  if (filters.to) query.to = filters.to
  if (filters.minAmount) query.minAmount = filters.minAmount
  if (filters.maxAmount) query.maxAmount = filters.maxAmount

  void router.replace({
    path: '/staff/transactions',
    query,
  })
}

function validateFilters(): string | null {
  const from = fromInput.value.trim()
  const to = toInput.value.trim()
  const minRaw = minAmountInput.value.trim()
  const maxRaw = maxAmountInput.value.trim()

  if (from && to && from > to) {
    return 'From date must not be after To date.'
  }
  if (minRaw) {
    const err = validateAmount(minRaw)
    if (err) return `Minimum amount: ${err}`
  }
  if (maxRaw) {
    const err = validateAmount(maxRaw)
    if (err) return `Maximum amount: ${err}`
  }
  if (minRaw && maxRaw) {
    const minMinor = toMinorUnits(minRaw)
    const maxMinor = toMinorUnits(maxRaw)
    if (minMinor !== null && maxMinor !== null && minMinor > maxMinor) {
      return 'Minimum amount must not exceed maximum amount.'
    }
  }
  return null
}

function applyFilters(): void {
  const validationErr = validateFilters()
  if (validationErr) {
    filterError.value = validationErr
    return
  }
  filterError.value = null
  pushQuery(1, currentPageSize.value, {
    status: statusInput.value,
    from: fromInput.value.trim(),
    to: toInput.value.trim(),
    minAmount: minAmountInput.value.trim(),
    maxAmount: maxAmountInput.value.trim(),
  })
}

function resetFilters(): void {
  filterError.value = null
  statusInput.value = ''
  fromInput.value = ''
  toInput.value = ''
  minAmountInput.value = ''
  maxAmountInput.value = ''
  pushQuery(1, currentPageSize.value, {
    status: '',
    from: '',
    to: '',
    minAmount: '',
    maxAmount: '',
  })
}

function handlePageSizeChange(event: Event): void {
  const target = event.target as HTMLSelectElement
  const nextSize = parseAllowedPageSize(target.value)
  pushQuery(1, nextSize, {
    status: currentStatus.value,
    from: currentFrom.value,
    to: currentTo.value,
    minAmount: currentMinAmount.value,
    maxAmount: currentMaxAmount.value,
  })
}

function goToPage(nextPage: number): void {
  pushQuery(nextPage, currentPageSize.value, {
    status: currentStatus.value,
    from: currentFrom.value,
    to: currentTo.value,
    minAmount: currentMinAmount.value,
    maxAmount: currentMaxAmount.value,
  })
}

async function handleStatusAction(txId: string, nextStatus: StaffReviewStatus): Promise<void> {
  pendingIds.value = { ...pendingIds.value, [txId]: true }
  try {
    const updated = await updateStaffTransactionStatus(txId, nextStatus)
    if (data.value) {
      data.value = {
        ...data.value,
        items: data.value.items.map((item) => (item.id === txId ? updated : item)),
      }
    }
    toast.show(
      nextStatus === 'flagged' ? 'Transaction flagged for review.' : 'Transaction approved.',
      'success',
    )
  } catch (err) {
    const msg = err instanceof ApiError ? err.message : 'Unable to update transaction status.'
    toast.show(msg, 'error')
  } finally {
    const nextPending = { ...pendingIds.value }
    delete nextPending[txId]
    pendingIds.value = nextPending
  }
}

watch(
  [
    currentPage,
    currentPageSize,
    currentStatus,
    currentFrom,
    currentTo,
    currentMinAmount,
    currentMaxAmount,
  ],
  () => {
    statusInput.value = currentStatus.value
    fromInput.value = currentFrom.value
    toInput.value = currentTo.value
    minAmountInput.value = currentMinAmount.value
    maxAmountInput.value = currentMaxAmount.value
    void fetchTransactions()
  },
  { immediate: true },
)
</script>

<template>
  <AppShell>
    <div class="space-y-6">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 class="text-2xl font-bold text-slate-900">Transaction review</h1>
          <p class="text-sm text-slate-600">
            Filter customer transfers and flag or approve items for review.
          </p>
        </div>

        <div class="flex items-center gap-2">
          <label :for="pageSizeId" class="text-sm font-medium text-slate-700">Rows per page</label>
          <select
            :id="pageSizeId"
            :value="currentPageSize"
            class="rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-sm text-slate-900 focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-indigo-600"
            @change="handlePageSizeChange"
          >
            <option v-for="size in ALLOWED_PAGE_SIZES" :key="size" :value="size">
              {{ size }}
            </option>
          </select>
        </div>
      </div>

      <form
        class="rounded-xl border border-slate-200 bg-white p-4 shadow-sm"
        @submit.prevent="applyFilters"
      >
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
          <div>
            <label :for="statusId" class="block text-xs font-medium text-slate-700">Status</label>
            <select
              :id="statusId"
              v-model="statusInput"
              class="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900"
            >
              <option value="">All</option>
              <option value="completed">completed</option>
              <option value="flagged">flagged</option>
              <option value="approved">approved</option>
            </select>
          </div>

          <div>
            <label :for="fromId" class="block text-xs font-medium text-slate-700">From date</label>
            <input
              :id="fromId"
              v-model="fromInput"
              type="date"
              class="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900"
            />
          </div>

          <div>
            <label :for="toId" class="block text-xs font-medium text-slate-700">To date</label>
            <input
              :id="toId"
              v-model="toInput"
              type="date"
              class="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900"
            />
          </div>

          <div>
            <label :for="minAmountId" class="block text-xs font-medium text-slate-700">
              Min amount (NPR)
            </label>
            <input
              :id="minAmountId"
              v-model="minAmountInput"
              type="text"
              inputmode="decimal"
              placeholder="0.01"
              class="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900"
            />
          </div>

          <div>
            <label :for="maxAmountId" class="block text-xs font-medium text-slate-700">
              Max amount (NPR)
            </label>
            <input
              :id="maxAmountId"
              v-model="maxAmountInput"
              type="text"
              inputmode="decimal"
              placeholder="1000000.00"
              class="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900"
            />
          </div>
        </div>

        <p v-if="filterError" class="mt-3 text-sm text-rose-600" role="alert">
          {{ filterError }}
        </p>

        <div class="mt-4 flex items-center gap-2">
          <BaseButton type="submit">Apply</BaseButton>
          <BaseButton type="button" variant="secondary" @click="resetFilters">Reset</BaseButton>
        </div>
      </form>

      <LoadingSkeleton v-if="loading" :lines="6" />

      <InlineAlert
        v-else-if="errorMessage"
        variant="error"
        :message="errorMessage"
        retry-label="Retry"
        @retry="fetchTransactions"
      />

      <section
        v-else-if="data"
        class="rounded-xl border border-slate-200 bg-white shadow-sm"
        aria-label="Staff transactions"
      >
        <div v-if="data.items.length === 0" class="p-8 text-center">
          <p class="text-sm font-medium text-slate-800">No transactions match the current filters</p>
          <p class="mt-1 text-sm text-slate-500">Adjust your filter criteria or reset filters.</p>
        </div>

        <template v-else>
          <ul class="divide-y divide-slate-200 md:hidden">
            <li v-for="tx in data.items" :key="tx.id" class="space-y-2 px-4 py-4">
              <div class="flex items-center justify-between gap-2">
                <span class="font-mono text-xs font-semibold text-slate-700">
                  {{ tx.reference }}
                </span>
                <StatusBadge :status="tx.status" />
              </div>
              <div class="flex items-baseline justify-between gap-2">
                <div>
                  <p class="text-sm font-medium text-slate-900">{{ tx.customerName }}</p>
                  <p class="text-xs text-slate-500">{{ tx.customerEmail }}</p>
                </div>
                <p class="text-sm font-semibold text-slate-900">
                  {{ formatMoney(tx.amount, 'NPR') }}
                </p>
              </div>
              <p class="text-xs text-slate-600">
                To: {{ tx.beneficiaryName }} ({{ tx.beneficiaryAccountNumber }})
              </p>
              <p class="text-xs text-slate-500">{{ formatLocalDateTime(tx.createdAt) }}</p>
              <div class="flex items-center gap-2 pt-1">
                <BaseButton
                  v-if="tx.status !== 'flagged'"
                  variant="secondary"
                  :disabled="Boolean(pendingIds[tx.id])"
                  @click="handleStatusAction(tx.id, 'flagged')"
                >
                  Flag
                </BaseButton>
                <BaseButton
                  v-if="tx.status !== 'approved'"
                  variant="secondary"
                  :disabled="Boolean(pendingIds[tx.id])"
                  @click="handleStatusAction(tx.id, 'approved')"
                >
                  Approve
                </BaseButton>
              </div>
            </li>
          </ul>

          <div class="hidden overflow-x-auto md:block">
            <table class="w-full text-left text-sm">
              <thead class="border-b border-slate-200 bg-slate-50 text-xs uppercase text-slate-500">
                <tr>
                  <th scope="col" class="px-4 py-3 font-medium">Reference</th>
                  <th scope="col" class="px-4 py-3 font-medium">Customer</th>
                  <th scope="col" class="px-4 py-3 font-medium">Beneficiary</th>
                  <th scope="col" class="px-4 py-3 font-medium">Amount</th>
                  <th scope="col" class="px-4 py-3 font-medium">Status</th>
                  <th scope="col" class="px-4 py-3 font-medium">Date</th>
                  <th scope="col" class="px-4 py-3 font-medium">Actions</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-slate-200">
                <tr v-for="tx in data.items" :key="tx.id">
                  <td class="whitespace-nowrap px-4 py-3.5 font-mono text-xs text-slate-700">
                    {{ tx.reference }}
                  </td>
                  <td class="px-4 py-3.5">
                    <div class="font-medium text-slate-900">{{ tx.customerName }}</div>
                    <div class="text-xs text-slate-500">{{ tx.customerEmail }}</div>
                  </td>
                  <td class="px-4 py-3.5">
                    <div class="font-medium text-slate-900">{{ tx.beneficiaryName }}</div>
                    <div class="font-mono text-xs text-slate-500">
                      {{ tx.beneficiaryAccountNumber }}
                    </div>
                  </td>
                  <td class="whitespace-nowrap px-4 py-3.5 font-semibold text-slate-900">
                    {{ formatMoney(tx.amount, 'NPR') }}
                  </td>
                  <td class="whitespace-nowrap px-4 py-3.5">
                    <StatusBadge :status="tx.status" />
                  </td>
                  <td class="whitespace-nowrap px-4 py-3.5 text-slate-600">
                    {{ formatLocalDateTime(tx.createdAt) }}
                  </td>
                  <td class="whitespace-nowrap px-4 py-3.5">
                    <div class="flex items-center gap-2">
                      <BaseButton
                        v-if="tx.status !== 'flagged'"
                        variant="secondary"
                        :disabled="Boolean(pendingIds[tx.id])"
                        @click="handleStatusAction(tx.id, 'flagged')"
                      >
                        Flag
                      </BaseButton>
                      <BaseButton
                        v-if="tx.status !== 'approved'"
                        variant="secondary"
                        :disabled="Boolean(pendingIds[tx.id])"
                        @click="handleStatusAction(tx.id, 'approved')"
                      >
                        Approve
                      </BaseButton>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>

        <div
          class="flex flex-col gap-3 border-t border-slate-200 px-6 py-4 text-sm sm:flex-row sm:items-center sm:justify-between"
        >
          <p class="text-slate-600">
            Page <span class="font-semibold text-slate-900">{{ currentPage }}</span> of
            <span class="font-semibold text-slate-900">{{ totalPages }}</span>
            ({{ data.total }} total)
          </p>
          <div class="flex items-center gap-2">
            <BaseButton
              variant="secondary"
              :disabled="currentPage <= 1"
              @click="goToPage(currentPage - 1)"
            >
              Previous
            </BaseButton>
            <BaseButton
              variant="secondary"
              :disabled="currentPage >= totalPages"
              @click="goToPage(currentPage + 1)"
            >
              Next
            </BaseButton>
          </div>
        </div>
      </section>
    </div>
  </AppShell>
</template>
