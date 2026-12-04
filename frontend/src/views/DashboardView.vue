<!-- Customer dashboard view showing account balance summary and the last 5 transactions. -->
<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { getDashboard } from '@/api/account'
import { ApiError } from '@/api/http'
import type { DashboardResponse } from '@/api/types'
import AppShell from '@/components/AppShell.vue'
import InlineAlert from '@/components/InlineAlert.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { formatLocalDateTime } from '@/utils/date'
import { formatMoney } from '@/utils/money'

const dashboard = ref<DashboardResponse | null>(null)
const loading = ref(true)
const errorMessage = ref<string | null>(null)

async function loadDashboard(): Promise<void> {
  loading.value = true
  errorMessage.value = null
  try {
    dashboard.value = await getDashboard()
  } catch (err) {
    errorMessage.value =
      err instanceof ApiError ? err.message : 'Unable to load dashboard right now.'
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void loadDashboard()
})
</script>

<template>
  <AppShell>
    <div class="space-y-6">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 class="text-2xl font-bold text-slate-900">Dashboard</h1>
          <p class="text-sm text-slate-600">Account balance and latest activity.</p>
        </div>
        <RouterLink
          to="/send"
          class="inline-flex items-center justify-center rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white hover:bg-indigo-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600"
        >
          Send money
        </RouterLink>
      </div>

      <LoadingSkeleton v-if="loading" :lines="5" />

      <InlineAlert
        v-else-if="errorMessage"
        variant="error"
        :message="errorMessage"
        retry-label="Retry"
        @retry="loadDashboard"
      />

      <template v-else-if="dashboard">
        <section
          class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm"
          aria-label="Account summary"
        >
          <div class="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
            <div>
              <p class="text-xs font-semibold uppercase tracking-wider text-slate-500">
                Available Balance ({{ dashboard.currency }})
              </p>
              <p class="mt-1 text-3xl font-bold tracking-tight text-slate-900">
                {{ formatMoney(dashboard.balance, dashboard.currency) }}
              </p>
            </div>
            <div class="text-sm text-slate-600">
              <span class="font-medium text-slate-500">Account Number:</span>
              <span class="ml-1 font-mono font-semibold text-slate-900">
                {{ dashboard.accountNumber }}
              </span>
            </div>
          </div>
        </section>

        <section
          class="rounded-xl border border-slate-200 bg-white shadow-sm"
          aria-label="Recent transactions"
        >
          <div class="flex items-center justify-between border-b border-slate-200 px-6 py-4">
            <h2 class="text-base font-semibold text-slate-900">Recent transactions</h2>
            <RouterLink
              to="/history"
              class="text-sm font-medium text-indigo-600 hover:text-indigo-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600"
            >
              View all
            </RouterLink>
          </div>

          <div v-if="dashboard.recentTransactions.length === 0" class="p-8 text-center">
            <p class="text-sm font-medium text-slate-800">No transfers yet</p>
            <p class="mt-1 text-sm text-slate-500">
              Send money to a saved beneficiary to see recent activity here.
            </p>
          </div>

          <template v-else>
            <!-- Stacked cards keep the dashboard readable at 360px viewport widths. -->
            <ul class="divide-y divide-slate-200 md:hidden">
              <li
                v-for="tx in dashboard.recentTransactions"
                :key="tx.id"
                class="space-y-2 px-4 py-4"
              >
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
                    {{ formatMoney(tx.amount, dashboard.currency) }}
                  </p>
                </div>
                <p class="text-xs text-slate-500">{{ formatLocalDateTime(tx.createdAt) }}</p>
              </li>
            </ul>

            <div class="hidden overflow-x-auto md:block">
              <table class="w-full text-left text-sm">
                <thead
                  class="border-b border-slate-200 bg-slate-50 text-xs uppercase text-slate-500"
                >
                  <tr>
                    <th scope="col" class="px-6 py-3 font-medium">Reference</th>
                    <th scope="col" class="px-6 py-3 font-medium">Beneficiary</th>
                    <th scope="col" class="px-6 py-3 font-medium">Amount</th>
                    <th scope="col" class="px-6 py-3 font-medium">Status</th>
                    <th scope="col" class="px-6 py-3 font-medium">Date</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-slate-200">
                  <tr v-for="tx in dashboard.recentTransactions" :key="tx.id">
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
                      {{ formatMoney(tx.amount, dashboard.currency) }}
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
        </section>
      </template>
    </div>
  </AppShell>
</template>
