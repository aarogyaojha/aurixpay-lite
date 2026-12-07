import { beforeEach, describe, expect, it } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter } from '../index'
import { useAuthStore } from '@/stores/auth'

describe('router guards', () => {
  beforeEach(() => {
    sessionStorage.clear()
    setActivePinia(createPinia())
  })

  it('redirects unauthenticated users from protected routes to /login', async () => {
    const router = createAppRouter(createMemoryHistory())
    await router.push('/dashboard')
    await router.isReady()

    expect(router.currentRoute.value.path).toBe('/login')
  })

  it('redirects authenticated customer hitting /login to /dashboard', async () => {
    sessionStorage.setItem(
      'aurixpay.auth',
      JSON.stringify({
        token: 'jwt-customer',
        user: { id: 'u-1', fullName: 'Alice', email: 'alice@aurix.test', role: 'customer' },
      }),
    )
    setActivePinia(createPinia())
    useAuthStore()

    const router = createAppRouter(createMemoryHistory())
    await router.push('/login')
    await router.isReady()

    expect(router.currentRoute.value.path).toBe('/dashboard')
  })

  it('redirects staff users hitting customer routes to /staff/transactions', async () => {
    sessionStorage.setItem(
      'aurixpay.auth',
      JSON.stringify({
        token: 'jwt-staff',
        user: { id: 's-1', fullName: 'Staff', email: 'staff@aurix.test', role: 'staff' },
      }),
    )
    setActivePinia(createPinia())
    useAuthStore()

    const router = createAppRouter(createMemoryHistory())
    await router.push('/send')
    await router.isReady()

    expect(router.currentRoute.value.path).toBe('/staff/transactions')
  })
})
