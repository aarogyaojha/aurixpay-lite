import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter } from '@/router'
import LoginView from '../LoginView.vue'

describe('LoginView', () => {
  beforeEach(() => {
    sessionStorage.clear()
    setActivePinia(createPinia())
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    sessionStorage.clear()
  })

  function mountLogin() {
    const pinia = createPinia()
    setActivePinia(pinia)
    const router = createAppRouter(createMemoryHistory())
    return {
      router,
      wrapper: mount(LoginView, {
        global: {
          plugins: [pinia, router],
        },
      }),
    }
  }

  it('validates email and password before calling fetch', async () => {
    const fetchMock = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchMock)

    const { wrapper } = mountLogin()

    await wrapper.find('form').trigger('submit.prevent')
    expect(wrapper.text()).toContain('Email is required.')
    expect(wrapper.text()).toContain('Password is required.')
    expect(fetchMock).not.toHaveBeenCalled()

    await wrapper.find('#login-email').setValue('not-an-email')
    await wrapper.find('#login-password').setValue('x'.repeat(73))
    await wrapper.find('form').trigger('submit.prevent')
    expect(wrapper.text()).toContain('Enter a valid email address.')
    expect(wrapper.text()).toContain('Password must be at most 72 bytes.')
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('displays server 401 message and disables button while pending', async () => {
    let resolveFetch!: (res: Response) => void
    const fetchMock = vi.fn<typeof fetch>().mockImplementation(
      () =>
        new Promise<Response>((resolve) => {
          resolveFetch = resolve
        }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const { wrapper } = mountLogin()

    await wrapper.find('#login-email').setValue('alice@aurix.test')
    await wrapper.find('#login-password').setValue('wrong-password')
    await wrapper.find('form').trigger('submit.prevent')

    const submitBtn = wrapper.find('button[type="submit"]')
    expect(submitBtn.attributes('disabled')).toBeDefined()

    resolveFetch(
      new Response(
        JSON.stringify({
          error: { code: 'INVALID_CREDENTIALS', message: 'invalid email or password' },
        }),
        { status: 401, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    await flushPromises()

    expect(wrapper.text()).toContain('invalid email or password')
    expect(submitBtn.attributes('disabled')).toBeUndefined()
  })

  it('shows generic lockout-style message when backend is unreachable', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>().mockRejectedValue(new TypeError('Failed to fetch')),
    )

    const { wrapper } = mountLogin()

    await wrapper.find('#login-email').setValue('alice@aurix.test')
    await wrapper.find('#login-password').setValue('secret123')
    await wrapper.find('form').trigger('submit.prevent')
    await flushPromises()

    expect(wrapper.text()).toContain('Sign-in is temporarily unavailable')
  })
})
