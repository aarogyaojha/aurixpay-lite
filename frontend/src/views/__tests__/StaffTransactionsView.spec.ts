import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter } from '@/router'
import StaffTransactionsView from '../StaffTransactionsView.vue'

describe('StaffTransactionsView', () => {
  function setAuth(role: 'staff' | 'customer') {
    sessionStorage.setItem(
      'aurixpay.auth',
      JSON.stringify({
        token: `jwt-${role}`,
        user: {
          id: role === 'staff' ? 's-1' : 'u-1',
          fullName: role === 'staff' ? 'Aurix Staff' : 'Alice Shrestha',
          email: role === 'staff' ? 'staff@aurix.test' : 'alice@aurix.test',
          role,
        },
      }),
    )
  }

  beforeEach(() => {
    setAuth('staff')
    setActivePinia(createPinia())
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    sessionStorage.clear()
  })

  async function mountStaffView(
    initialPath = '/staff/transactions',
    fetchImpl?: ReturnType<typeof vi.fn<typeof fetch>>,
  ) {
    const mockFetch =
      fetchImpl ??
      vi.fn<typeof fetch>(async () => {
        return new Response(
          JSON.stringify({
            items: [
              {
                id: 'tx-1',
                reference: 'AXSEED2026120101',
                customerName: 'Alice Shrestha',
                customerEmail: 'alice@aurix.test',
                beneficiaryName: 'Sita Gurung',
                beneficiaryAccountNumber: '100100200301',
                amount: '1200.00',
                status: 'completed',
                reviewedAt: null,
                createdAt: '2026-12-01T09:00:00Z',
              },
            ],
            page: 1,
            pageSize: 10,
            total: 1,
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

    const wrapper = mount(StaffTransactionsView, {
      global: {
        plugins: [pinia, router],
      },
    })
    await flushPromises()
    return { wrapper, router, mockFetch }
  }

  it('validates bad amount range without submitting', async () => {
    const { wrapper, mockFetch } = await mountStaffView()
    expect(mockFetch).toHaveBeenCalledTimes(1)

    await wrapper.get('input[placeholder="0.01"]').setValue('500')
    await wrapper.get('input[placeholder="1000000.00"]').setValue('100')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).toContain('Minimum amount must not exceed maximum amount.')
    expect(mockFetch).toHaveBeenCalledTimes(1)
  })

  it('builds query parameters on Apply', async () => {
    const { wrapper, router, mockFetch } = await mountStaffView('/staff/transactions?page=2')
    expect(mockFetch).toHaveBeenCalledTimes(1)

    await wrapper.get('select').findAll('option') // pageSize select is first, status is inside form
    await wrapper.get('form select').setValue('flagged')
    await wrapper.get('input[placeholder="0.01"]').setValue('100')
    await wrapper.get('input[placeholder="1000000.00"]').setValue('5000')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(router.currentRoute.value.query.page).toBe('1')
    expect(router.currentRoute.value.query.status).toBe('flagged')
    expect(router.currentRoute.value.query.minAmount).toBe('100')
    expect(router.currentRoute.value.query.maxAmount).toBe('5000')
    expect(String(mockFetch.mock.calls[1]?.[0])).toBe(
      '/api/v1/staff/transactions?page=1&pageSize=10&status=flagged&minAmount=100&maxAmount=5000',
    )
  })

  it('updates row in place when Flag action succeeds', async () => {
    const mockFetch = vi.fn<typeof fetch>(async (_input, init) => {
      if (init?.method === 'PATCH') {
        return new Response(
          JSON.stringify({
            id: 'tx-1',
            reference: 'AXSEED2026120101',
            customerName: 'Alice Shrestha',
            customerEmail: 'alice@aurix.test',
            beneficiaryName: 'Sita Gurung',
            beneficiaryAccountNumber: '100100200301',
            amount: '1200.00',
            status: 'flagged',
            reviewedAt: '2026-12-07T04:00:00Z',
            createdAt: '2026-12-01T09:00:00Z',
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      return new Response(
        JSON.stringify({
          items: [
            {
              id: 'tx-1',
              reference: 'AXSEED2026120101',
              customerName: 'Alice Shrestha',
              customerEmail: 'alice@aurix.test',
              beneficiaryName: 'Sita Gurung',
              beneficiaryAccountNumber: '100100200301',
              amount: '1200.00',
              status: 'completed',
              reviewedAt: null,
              createdAt: '2026-12-01T09:00:00Z',
            },
          ],
          page: 1,
          pageSize: 10,
          total: 1,
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    })

    const { wrapper } = await mountStaffView('/staff/transactions', mockFetch)
    const flagBtn = wrapper.findAll('button').find((b) => b.text() === 'Flag')
    expect(flagBtn).toBeDefined()
    await flagBtn!.trigger('click')
    await flushPromises()

    expect(mockFetch).toHaveBeenCalledTimes(2)
    expect(String(mockFetch.mock.calls[1]?.[0])).toBe('/api/v1/staff/transactions/tx-1/status')
    expect(wrapper.text()).toContain('flagged')
  })

  it('enforces role guards for customer and staff routes', async () => {
    setAuth('customer')
    const piniaCust = createPinia()
    setActivePinia(piniaCust)
    const custRouter = createAppRouter(createMemoryHistory())
    await custRouter.push('/staff/transactions')
    await custRouter.isReady()
    expect(custRouter.currentRoute.value.path).toBe('/dashboard')

    setAuth('staff')
    const piniaStaff = createPinia()
    setActivePinia(piniaStaff)
    const staffRouter = createAppRouter(createMemoryHistory())
    await staffRouter.push('/dashboard')
    await staffRouter.isReady()
    expect(staffRouter.currentRoute.value.path).toBe('/staff/transactions')
  })
})
