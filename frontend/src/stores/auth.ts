/**
 * Pinia auth store managing JWT access token and user identity in sessionStorage.
 *
 * Tradeoff: storing the JWT in sessionStorage keeps sessions isolated per tab and clears
 * them on tab close, but JavaScript-accessible storage carries XSS exposure. In production,
 * the backend should issue httpOnly, Secure, SameSite cookies instead.
 */
import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { login as apiLogin } from '@/api/auth'
import type { PublicUser } from '@/api/types'

const STORAGE_KEY = 'aurixpay.auth'

interface StoredSession {
  token: string
  user: PublicUser
}

function readStoredSession(): StoredSession | null {
  try {
    const raw = sessionStorage.getItem(STORAGE_KEY)
    if (!raw) return null
    const parsed = JSON.parse(raw) as Partial<StoredSession>
    if (
      typeof parsed.token === 'string' &&
      parsed.token !== '' &&
      parsed.user &&
      typeof parsed.user.id === 'string' &&
      typeof parsed.user.role === 'string'
    ) {
      return { token: parsed.token, user: parsed.user }
    }
  } catch {
    // Ignore corrupted storage and start unauthenticated.
  }
  sessionStorage.removeItem(STORAGE_KEY)
  return null
}

/** Pinia store holding the active user session and login/logout actions. */
export const useAuthStore = defineStore('auth', () => {
  const initial = readStoredSession()

  const token = ref<string | null>(initial?.token ?? null)
  const user = ref<PublicUser | null>(initial?.user ?? null)
  const sessionMessage = ref<string | null>(null)

  const isAuthenticated = computed(() => Boolean(token.value && user.value))

  /** Authenticates via POST /api/v1/auth/login and persists session in sessionStorage. */
  async function login(email: string, password: string): Promise<PublicUser> {
    const res = await apiLogin({ email, password })
    token.value = res.accessToken
    user.value = res.user
    sessionMessage.value = null
    sessionStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({ token: res.accessToken, user: res.user } satisfies StoredSession),
    )
    return res.user
  }

  /** Clears session state and optionally records why the user was signed out. */
  function logout(reason?: string): void {
    token.value = null
    user.value = null
    sessionStorage.removeItem(STORAGE_KEY)
    sessionMessage.value = reason ?? null
  }

  /** Dismisses the login banner message once shown or acknowledged. */
  function clearSessionMessage(): void {
    sessionMessage.value = null
  }

  return {
    token,
    user,
    sessionMessage,
    isAuthenticated,
    login,
    logout,
    clearSessionMessage,
  }
})
