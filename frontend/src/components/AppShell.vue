<!-- Authenticated application shell with responsive navigation bar and logout action. -->
<script setup lang="ts">
import { computed, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import ToastContainer from './ToastContainer.vue'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const mobileMenuOpen = ref(false)

const customerNavItems = [
  { to: '/dashboard', label: 'Dashboard' },
  { to: '/beneficiaries', label: 'Beneficiaries' },
  { to: '/send', label: 'Send money' },
  { to: '/history', label: 'History' },
]

const staffNavItems = [{ to: '/staff/transactions', label: 'Transactions' }]

const navItems = computed(() =>
  auth.user?.role === 'staff' ? staffNavItems : customerNavItems,
)

const homePath = computed(() =>
  auth.user?.role === 'staff' ? '/staff/transactions' : '/dashboard',
)

function isActive(path: string): boolean {
  return route.path === path
}

function handleLogout(): void {
  auth.logout()
  mobileMenuOpen.value = false
  void router.push('/login')
}
</script>

<template>
  <div class="min-h-screen bg-slate-50">
    <header class="border-b border-slate-200 bg-white">
      <div class="mx-auto flex max-w-5xl items-center justify-between px-4 pb-4 pt-6">
        <div class="flex items-center gap-6">
          <RouterLink
            :to="homePath"
            class="text-base font-bold tracking-tight text-indigo-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600"
          >
            AurixPay Lite
          </RouterLink>

          <nav aria-label="Primary" class="hidden items-center gap-1 md:flex">
            <RouterLink
              v-for="item in navItems"
              :key="item.to"
              :to="item.to"
              class="rounded-lg px-3 py-1.5 text-sm font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600"
              :class="
                isActive(item.to)
                  ? 'bg-indigo-50 text-indigo-700'
                  : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'
              "
            >
              {{ item.label }}
            </RouterLink>
          </nav>
        </div>

        <div class="hidden items-center gap-4 md:flex">
          <span class="text-sm text-slate-600">{{ auth.user?.fullName }}</span>
          <button
            type="button"
            class="rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-sm font-medium text-slate-700 hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-700"
            @click="handleLogout"
          >
            Logout
          </button>
        </div>

        <button
          type="button"
          class="inline-flex items-center rounded-lg border border-slate-300 px-3 py-1.5 text-sm font-medium text-slate-700 hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600 md:hidden"
          :aria-expanded="mobileMenuOpen"
          aria-controls="mobile-nav"
          @click="mobileMenuOpen = !mobileMenuOpen"
        >
          {{ mobileMenuOpen ? 'Close' : 'Menu' }}
        </button>
      </div>

      <div
        v-if="mobileMenuOpen"
        id="mobile-nav"
        class="border-t border-slate-200 bg-white px-4 py-3 md:hidden"
      >
        <nav aria-label="Mobile" class="flex flex-col gap-1">
          <RouterLink
            v-for="item in navItems"
            :key="item.to"
            :to="item.to"
            class="rounded-lg px-3 py-2 text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600"
            :class="
              isActive(item.to)
                ? 'bg-indigo-50 text-indigo-700'
                : 'text-slate-700 hover:bg-slate-100'
            "
            @click="mobileMenuOpen = false"
          >
            {{ item.label }}
          </RouterLink>
        </nav>
        <div class="mt-3 flex items-center justify-between border-t border-slate-100 pt-3">
          <span class="text-sm font-medium text-slate-700">{{ auth.user?.fullName }}</span>
          <button
            type="button"
            class="rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-sm font-medium text-slate-700 hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-700"
            @click="handleLogout"
          >
            Logout
          </button>
        </div>
      </div>
    </header>

    <main class="mx-auto max-w-5xl px-4 py-6">
      <slot />
    </main>

    <ToastContainer />
  </div>
</template>
