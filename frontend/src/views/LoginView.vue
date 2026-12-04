<!-- Public login screen with client validation, session-expired banner, and demo credential hint. -->
<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError } from '@/api/http'
import BaseButton from '@/components/BaseButton.vue'
import BaseInput from '@/components/BaseInput.vue'
import InlineAlert from '@/components/InlineAlert.vue'
import { useAuthStore } from '@/stores/auth'

const router = useRouter()
const auth = useAuthStore()

const email = ref('')
const password = ref('')
const loading = ref(false)
const formError = ref<string | null>(null)
const fieldErrors = reactive<{ email: string | null; password: string | null }>({
  email: null,
  password: null,
})

function validate(): boolean {
  fieldErrors.email = null
  fieldErrors.password = null

  const trimmedEmail = email.value.trim()
  if (!trimmedEmail) {
    fieldErrors.email = 'Email is required.'
  } else if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(trimmedEmail)) {
    fieldErrors.email = 'Enter a valid email address.'
  }

  if (!password.value) {
    fieldErrors.password = 'Password is required.'
  } else if (new TextEncoder().encode(password.value).length > 72) {
    fieldErrors.password = 'Password must be at most 72 bytes.'
  }

  return !fieldErrors.email && !fieldErrors.password
}

async function handleSubmit(): Promise<void> {
  if (loading.value) return
  formError.value = null
  auth.clearSessionMessage()

  if (!validate()) {
    return
  }

  loading.value = true
  try {
    const user = await auth.login(email.value.trim(), password.value)
    await router.push(user.role === 'staff' ? '/staff' : '/dashboard')
  } catch (err) {
    if (err instanceof ApiError) {
      if (err.isNetworkError) {
        formError.value =
          'Sign-in is temporarily unavailable because the server cannot be reached. Please try again shortly.'
      } else if (err.status === 401) {
        formError.value = err.message
      } else {
        const mapped = err.fieldErrorsMap()
        fieldErrors.email = mapped.email ?? null
        fieldErrors.password = mapped.password ?? null
        formError.value = err.message
      }
    } else {
      formError.value = 'Unexpected error during sign-in. Please try again.'
    }
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <main class="flex min-h-screen items-center justify-center bg-slate-50 px-4 py-8">
    <div class="w-full max-w-md space-y-6">
      <div class="text-center">
        <p class="text-xs font-semibold uppercase tracking-wider text-indigo-600">AurixPay Lite</p>
        <h1 class="mt-1 text-2xl font-bold tracking-tight text-slate-900">
          Sign in to your account
        </h1>
        <p class="mt-1 text-sm text-slate-600">Manage beneficiaries, transfers, and history.</p>
      </div>

      <section class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
        <div class="space-y-4">
          <InlineAlert
            v-if="auth.sessionMessage"
            variant="warning"
            :message="auth.sessionMessage"
          />

          <InlineAlert v-if="formError" variant="error" :message="formError" />

          <form class="space-y-4" novalidate @submit.prevent="handleSubmit">
            <BaseInput
              id="login-email"
              v-model="email"
              label="Email"
              type="email"
              autocomplete="email"
              placeholder="alice@aurix.test"
              :error="fieldErrors.email"
              :disabled="loading"
              required
            />

            <BaseInput
              id="login-password"
              v-model="password"
              label="Password"
              type="password"
              autocomplete="current-password"
              placeholder="Enter your password"
              :error="fieldErrors.password"
              :disabled="loading"
              required
            />

            <BaseButton type="submit" variant="primary" :loading="loading" block>
              {{ loading ? 'Signing in...' : 'Sign in' }}
            </BaseButton>
          </form>
        </div>
      </section>

      <!-- Demo-only credential hint for local evaluation; must be removed in production. -->
      <aside class="rounded-xl border border-slate-200 bg-slate-100/80 p-4 text-xs text-slate-700">
        <p class="font-semibold text-slate-800">Demo accounts (local development only)</p>
        <ul class="mt-1.5 space-y-1">
          <li>
            Customers: <code>alice@aurix.test</code>, <code>bob@aurix.test</code>,
            <code>carol@aurix.test</code>
          </li>
          <li>Staff: <code>staff@aurix.test</code></li>
          <li>Default seed password: <code>dev-seed-password-change-me</code></li>
        </ul>
      </aside>
    </div>
  </main>
</template>
