<!-- Paginated customer transaction history with debounced search synced with URL query parameters. -->
<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '@/api/http'
import { listTransactions } from '@/api/transactions'
import type { HistoryPageResponse } from '@/api/types'
import AppShell from '@/components/AppShell.vue'
import BaseButton from '@/components/BaseButton.vue'
import InlineAlert from '@/components/InlineAlert.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { formatLocalDateTime } from '@/utils/date'
import { formatMoney } from '@/utils/money'

const ALLOWED_PAGE_SIZES = [10, 25, 50] as const
const SEARCH_DEBOUNCE_MS = 300

const route = useRoute()
const router = useRouter()

const loading = ref(true)
const searching = ref(false)
const errorMessage = ref<string | null>(null)
const data = ref<HistoryPageResponse | null>(null)

const pageSizeSelectId = useId()
const searchInputId = useId()

function parsePositiveInt(raw: unknown, fallback: number): number {
  if (typeof raw !== 'string') return fallback
  const n = Number.parseInt(raw, 10)
  return Number.isFinite(n) && n >= 1 ? n : fallback
}

function parseAllowedPageSize(raw: unknown): number {
  const n = parsePositiveInt(raw, 10)
  return (ALLOWED_PAGE_SIZES as readonly number[]).includes(n) ? n : 10
}

function parseQueryString(raw: unknown): string {
  return typeof raw === 'string' ? raw.trim() : ''
}

const currentPage = computed(() => parsePositiveInt(route.query.page, 1))
const currentPageSize = computed(() => parseAllowedPageSize(route.query.pageSize))
const currentQ = computed(() => parseQueryString(route.query.q))

const searchInput = ref(currentQ.value)
let debounceTimer: ReturnType<typeof setTimeout> | null = null

const totalPages = computed(() => {
  if (!data.value || data.value.total === 0) return 1
  return Math.ceil(data.value.total / currentPageSize.value)
})

async function fetchHistory(): Promise<void> {
  loading.value = true
  searching.value = currentQ.value !== ''
  errorMessage.value = null
  try {
    data.value = await listTransactions(
      currentPage.value,
      currentPageSize.value,
      currentQ.value || undefined,
    )
  } catch (err) {
    errorMessage.value =
      err instanceof ApiError ? err.message : 'Unable to load transaction history.'
  } finally {
    loading.value = false
    searching.value = false
  }
}

function updateQuery(nextPage: number, nextPageSize: number, nextQ = currentQ.value): void {
  const query: Record<string, string> = {
    page: String(nextPage),
    pageSize: String(nextPageSize),
  }
  const trimmedQ = nextQ.trim()
  if (trimmedQ !== '') {
    query.q = trimmedQ
  }
  void router.replace({
    path: '/history',
    query,
  })
}

function handlePageSizeChange(event: Event): void {
  const target = event.target as HTMLSelectElement
  const nextSize = parseAllowedPageSize(target.value)
  updateQuery(1, nextSize)
}

function clearSearch(): void {
  if (debounceTimer !== null) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
  searchInput.value = ''
  if (currentQ.value !== '') {
    updateQuery(1, currentPageSize.value, '')
  }
}

watch(searchInput, (nextVal) => {
  if (debounceTimer !== null) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
  const trimmed = nextVal.trim()
  if (trimmed === currentQ.value) {
    return
  }
  debounceTimer = setTimeout(() => {
    debounceTimer = null
    updateQuery(1, currentPageSize.value, trimmed)
  }, SEARCH_DEBOUNCE_MS)
})

watch(currentQ, (nextQ) => {
  if (searchInput.value.trim() !== nextQ) {
    searchInput.value = nextQ
  }
})

watch(
  [currentPage, currentPageSize, currentQ],
  () => {
    void fetchHistory()
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  if (debounceTimer !== null) {
    clearTimeout(debounceTimer)
  }
})
</script>

<template>
  <AppShell>
    <div class="space-y-6">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 class="text-2xl font-bold text-slate-900">Transaction history</h1>
          <p class="text-sm text-slate-600">Complete record of your outgoing transfers.</p>
        </div>

        <div class="flex items-center gap-2">
          <label :for="pageSizeSelectId" class="text-sm font-medium text-slate-700">
            Rows per page
          </label>
          <select
            :id="pageSizeSelectId"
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

      <div class="flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
        <div class="w-full sm:max-w-md">
          <label :for="searchInputId" class="block text-sm font-medium text-slate-700">
            Search transactions
          </label>
          <div class="mt-1 flex items-center gap-2">
            <input
              :id="searchInputId"
              v-model="searchInput"
              type="search"
              maxlength="100"
              placeholder="Beneficiary, reference, or amount"
              class="w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-indigo-600"
            />
            <BaseButton
              v-if="searchInput.length > 0 || currentQ !== ''"
              type="button"
              variant="secondary"
              @click="clearSearch"
            >
              Clear
            </BaseButton>
          </div>
        </div>
        <p v-if="searching" class="text-sm font-medium text-indigo-600" role="status">
          Searching...
        </p>
      </div>

      <LoadingSkeleton v-if="loading" :lines="6" />

      <InlineAlert
        v-else-if="errorMessage"
        variant="error"
        :message="errorMessage"
        retry-label="Retry"
        @retry="fetchHistory"
      />

      <section
        v-else-if="data"
        class="rounded-xl border border-slate-200 bg-white shadow-sm"
        aria-label="Transactions"
      >
        <div v-if="data.items.length === 0" class="p-8 text-center">
          <p class="text-sm font-medium text-slate-800">
            {{ currentQ !== '' ? 'No transactions match your search' : 'No transactions found' }}
          </p>
          <p class="mt-1 text-sm text-slate-500">
            {{
              currentQ !== ''
                ? 'Try a different beneficiary name, reference, or exact amount.'
                : 'Completed transfers will appear here in newest-first order.'
            }}
          </p>
        </div>

        <template v-else>
          <!-- Render stacked cards on narrow screens so rows stay legible at 360px. -->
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
                  <p class="text-sm font-medium text-slate-900">{{ tx.beneficiaryName }}</p>
                  <p class="font-mono text-xs text-slate-500">
                    {{ tx.beneficiaryAccountNumber }}
                  </p>
                </div>
                <p class="text-sm font-semibold text-slate-900">
                  {{ formatMoney(tx.amount, 'NPR') }}
                </p>
              </div>
              <p v-if="tx.note" class="text-xs text-slate-600">{{ tx.note }}</p>
              <p class="text-xs text-slate-500">{{ formatLocalDateTime(tx.createdAt) }}</p>
            </li>
          </ul>

          <div class="hidden overflow-x-auto md:block">
            <table class="w-full text-left text-sm">
              <thead class="border-b border-slate-200 bg-slate-50 text-xs uppercase text-slate-500">
                <tr>
                  <th scope="col" class="px-6 py-3 font-medium">Reference</th>
                  <th scope="col" class="px-6 py-3 font-medium">Beneficiary</th>
                  <th scope="col" class="px-6 py-3 font-medium">Amount</th>
                  <th scope="col" class="px-6 py-3 font-medium">Status</th>
                  <th scope="col" class="px-6 py-3 font-medium">Date</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-slate-200">
                <tr v-for="tx in data.items" :key="tx.id">
                  <td class="whitespace-nowrap px-6 py-3.5 font-mono text-xs text-slate-700">
                    {{ tx.reference }}
                  </td>
                  <td class="px-6 py-3.5">
                    <div class="font-medium text-slate-900">{{ tx.beneficiaryName }}</div>
                    <div class="font-mono text-xs text-slate-500">
                      {{ tx.beneficiaryAccountNumber }}
                    </div>
                  </td>
                  <td class="whitespace-nowrap px-6 py-3.5 font-semibold text-slate-900">
                    {{ formatMoney(tx.amount, 'NPR') }}
                  </td>
                  <td class="whitespace-nowrap px-6 py-3.5">
                    <StatusBadge :status="tx.status" />
                  </td>
                  <td class="whitespace-nowrap px-6 py-3.5 text-slate-600">
                    {{ formatLocalDateTime(tx.createdAt) }}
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
              @click="updateQuery(currentPage - 1, currentPageSize)"
            >
              Previous
            </BaseButton>
            <BaseButton
              variant="secondary"
              :disabled="currentPage >= totalPages"
              @click="updateQuery(currentPage + 1, currentPageSize)"
            >
              Next
            </BaseButton>
          </div>
        </div>
      </section>
    </div>
  </AppShell>
</template>
