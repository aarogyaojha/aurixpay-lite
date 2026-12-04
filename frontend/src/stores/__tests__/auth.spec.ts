import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useAuthStore } from '../auth'

describe('auth store', () => {
  beforeEach(() => {
    sessionStorage.clear()
    setActivePinia(createPinia())
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    sessionStorage.clear()
  })

  it('logs in, persists to sessionStorage, and logs out cleanly', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(
      new Response(
        JSON.stringify({
          accessToken: 'jwt-abc',
          tokenType: 'Bearer',
          expiresIn: 3600,
          user: {
            id: 'u-1',
            fullName: 'Alice Shrestha',
            email: 'alice@aurix.test',
            role: 'customer',
          },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const store = useAuthStore()
    expect(store.isAuthenticated).toBe(false)

    await store.login('alice@aurix.test', 'secret')
    expect(store.isAuthenticated).toBe(true)
    expect(store.token).toBe('jwt-abc')
    expect(store.user?.email).toBe('alice@aurix.test')

    const saved = sessionStorage.getItem('aurixpay.auth')
    expect(saved).not.toBeNull()
    expect(JSON.parse(saved as string).token).toBe('jwt-abc')

    store.logout('Your session expired. Please sign in again.')
    expect(store.isAuthenticated).toBe(false)
    expect(store.token).toBeNull()
    expect(store.user).toBeNull()
    expect(store.sessionMessage).toBe('Your session expired. Please sign in again.')
    expect(sessionStorage.getItem('aurixpay.auth')).toBeNull()
  })

  it('restores valid session from sessionStorage on initialization', () => {
    sessionStorage.setItem(
      'aurixpay.auth',
      JSON.stringify({
        token: 'restored-jwt',
        user: {
          id: 'u-2',
          fullName: 'Bob Karki',
          email: 'bob@aurix.test',
          role: 'customer',
        },
      }),
    )

    setActivePinia(createPinia())
    const store = useAuthStore()
    expect(store.isAuthenticated).toBe(true)
    expect(store.token).toBe('restored-jwt')
    expect(store.user?.fullName).toBe('Bob Karki')
  })
})
