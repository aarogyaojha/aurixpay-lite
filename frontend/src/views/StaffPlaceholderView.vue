<!-- Placeholder screen shown to staff accounts until staff review endpoints are built. -->
<script setup lang="ts">
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const router = useRouter()
const auth = useAuthStore()

function handleLogout(): void {
  auth.logout()
  void router.push('/login')
}
</script>

<template>
  <main class="flex min-h-screen items-center justify-center bg-slate-50 px-4">
    <section
      class="w-full max-w-md rounded-xl border border-slate-200 bg-white p-6 text-center shadow-sm"
    >
      <p class="text-xs font-semibold uppercase tracking-wide text-indigo-600">AurixPay Lite</p>
      <h1 class="mt-2 text-2xl font-semibold text-slate-900">Staff area coming soon</h1>
      <p class="mt-2 text-sm text-slate-600">
        Signed in as <span class="font-medium text-slate-800">{{ auth.user?.fullName }}</span> ({{
          auth.user?.email
        }}). Staff review workflows are planned for a later step.
      </p>
      <button
        type="button"
        class="mt-6 inline-flex items-center justify-center rounded-lg bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900"
        @click="handleLogout"
      >
        Sign out
      </button>
    </section>
  </main>
</template>
