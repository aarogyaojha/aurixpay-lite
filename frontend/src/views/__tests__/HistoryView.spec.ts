import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter } from '@/router'
import HistoryView from '../HistoryView.vue'

describe('HistoryView', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    sessionStorage.setItem(
      'aurixpay.auth',
      JSON.stringify({
        token: 'jwt-customer',
        user: {
          id: 'u-1',
          fullName: 'Alice Shrestha',
          email: 'alice@aurix.test',
          role: 'customer',
        },
      }),
    )
    setActivePinia(createPinia())
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
    sessionStorage.clear()
  })

  async function mountHistoryView(
    initialPath = '/history',
    fetchImpl?: ReturnType<typeof vi.fn<typeof fetch>>,
  ) {
    const mockFetch =
      fetchImpl ??
      vi.fn<typeof fetch>(async () => {
        return new Response(
          JSON.stringify({
            items: [],
            page: 1,
            pageSize: 10,
            total: 0,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      })
    vi.stubGlobal('fetch', mockFetch)
    const pinia = createPinia()
    setActivePinia(pinia)
    const router = createAppRouter(createMemoryHistory())
    await router.push(initialPath)
    await router.isReady()

    const wrapper = mount(HistoryView, {
      global: {
        plugins: [pinia, router],
      },
    })
    await flushPromises()
    return { wrapper, router, mockFetch }
  }

  it('debounces search input and sends one request with URL sync', async () => {
    const { wrapper, router, mockFetch } = await mountHistoryView('/history')
    expect(mockFetch).toHaveBeenCalledTimes(1)

    const input = wrapper.get('input[type="search"]')
    await input.setValue('Ra')
    await input.setValue('Ram')
    await input.setValue('Ramesh')

    vi.advanceTimersByTime(299)
    await flushPromises()
    expect(mockFetch).toHaveBeenCalledTimes(1)

    vi.advanceTimersByTime(1)
    await flushPromises()
    expect(mockFetch).toHaveBeenCalledTimes(2)
    expect(String(mockFetch.mock.calls[1]?.[0])).toBe('/api/v1/transactions?page=1&pageSize=10&q=Ramesh')
    expect(router.currentRoute.value.query.q).toBe('Ramesh')
    expect(router.currentRoute.value.query.page).toBe('1')
  })

  it('resets page to 1 when q changes and clears search with clear button', async () => {
    const { wrapper, router, mockFetch } = await mountHistoryView('/history?page=2&pageSize=10')
    expect(String(mockFetch.mock.calls[0]?.[0])).toBe('/api/v1/transactions?page=2&pageSize=10')

    const input = wrapper.get('input[type="search"]')
    await input.setValue('AX2026')
    vi.advanceTimersByTime(300)
    await flushPromises()

    expect(router.currentRoute.value.query.page).toBe('1')
    expect(router.currentRoute.value.query.q).toBe('AX2026')
    expect(String(mockFetch.mock.calls[1]?.[0])).toBe('/api/v1/transactions?page=1&pageSize=10&q=AX2026')
    expect(wrapper.text()).toContain('No transactions match your search')

    const clearButton = wrapper.findAll('button').find((btn) => btn.text() === 'Clear')
    expect(clearButton).toBeDefined()
    await clearButton!.trigger('click')
    await flushPromises()

    expect(router.currentRoute.value.query.q).toBeUndefined()
    expect(router.currentRoute.value.query.page).toBe('1')
    expect(String(mockFetch.mock.calls[2]?.[0])).toBe('/api/v1/transactions?page=1&pageSize=10')
  })

  it('shows Searching state while a search request is pending', async () => {
    let resolveFetch!: (value: Response) => void
    const pendingFetch = vi.fn<typeof fetch>(
      () =>
        new Promise<Response>((resolve) => {
          resolveFetch = resolve
        }),
    )

    vi.stubGlobal('fetch', pendingFetch)
    const pinia = createPinia()
    setActivePinia(pinia)
    const router = createAppRouter(createMemoryHistory())
    await router.push('/history?page=1&pageSize=10&q=Ramesh')
    await router.isReady()

    const wrapper = mount(HistoryView, {
      global: {
        plugins: [pinia, router],
      },
    })
    await flushPromises()

    expect(wrapper.text()).toContain('Searching')

    resolveFetch(
      new Response(
        JSON.stringify({ items: [], page: 1, pageSize: 10, total: 0 }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    await flushPromises()

    expect(wrapper.text()).not.toContain('Searching')
    expect(wrapper.text()).toContain('No transactions match your search')
  })
})
