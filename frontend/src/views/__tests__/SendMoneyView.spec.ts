import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter } from '@/router'
import SendMoneyView from '../SendMoneyView.vue'

describe('SendMoneyView', () => {
  beforeEach(() => {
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
    vi.unstubAllGlobals()
    sessionStorage.clear()
  })

  async function mountSendView(fetchImpl: typeof fetch) {
    vi.stubGlobal('fetch', fetchImpl)
    const pinia = createPinia()
    setActivePinia(pinia)
    const router = createAppRouter(createMemoryHistory())
    await router.push('/send')
    await router.isReady()

    const wrapper = mount(SendMoneyView, {
      global: {
        plugins: [pinia, router],
      },
    })
    await flushPromises()
    return wrapper
  }

  function initialGetResponses(url: string): Response {
    if (url.endsWith('/api/v1/dashboard')) {
      return new Response(
        JSON.stringify({
          accountNumber: 'AURIX1000000001',
          currency: 'NPR',
          balance: '1000.00',
          recentTransactions: [],
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }
    if (url.endsWith('/api/v1/beneficiaries')) {
      return new Response(
        JSON.stringify([
          {
            id: '11111111-1111-1111-1111-111111111111',
            name: 'Sita Gurung',
            accountNumber: '100100200301',
            bankName: 'Nabil Bank',
            createdAt: '2026-12-03T04:49:00Z',
          },
        ]),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }
    throw new Error(`unexpected GET ${url}`)
  }

  it('rejects invalid amounts and shows early balance hint without submitting', async () => {
    const fetchMock = vi.fn<typeof fetch>(async (input) => initialGetResponses(String(input)))
    const wrapper = await mountSendView(fetchMock)

    await wrapper.find('#send-amount').setValue('10.999')
    await wrapper.find('form').trigger('submit.prevent')
    expect(wrapper.text()).toContain(
      'Amount must be a positive number with at most 2 decimal places.',
    )
    expect(fetchMock).toHaveBeenCalledTimes(2) // only dashboard + beneficiaries GETs

    await wrapper.find('#send-amount').setValue('1500.00')
    expect(wrapper.text()).toContain('This amount exceeds your available balance.')
  })

  it('prevents double submit while transfer request is pending', async () => {
    let resolveTransfer!: (res: Response) => void
    let transferCalls = 0

    const fetchMock = vi.fn<typeof fetch>((input, init) => {
      const url = String(input)
      if (url.endsWith('/api/v1/transfers') && init?.method === 'POST') {
        transferCalls++
        return new Promise<Response>((resolve) => {
          resolveTransfer = resolve
        })
      }
      return Promise.resolve(initialGetResponses(url))
    })

    const wrapper = await mountSendView(fetchMock)

    await wrapper.find('#send-amount').setValue('100.00')
    await wrapper.find('form').trigger('submit.prevent')
    await wrapper.find('form').trigger('submit.prevent')

    expect(transferCalls).toBe(1)
    expect(wrapper.find('button[type="submit"]').attributes('disabled')).toBeDefined()

    resolveTransfer(
      new Response(
        JSON.stringify({
          id: 'tx-1',
          reference: 'AX20261204TEST0001',
          fromAccountId: 'acct-1',
          beneficiaryId: '11111111-1111-1111-1111-111111111111',
          beneficiaryName: 'Sita Gurung',
          beneficiaryAccountNumber: '100100200301',
          amount: '100.00',
          note: null,
          status: 'completed',
          createdAt: '2026-12-04T05:00:00Z',
        }),
        { status: 201, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    await flushPromises()

    expect(wrapper.text()).toContain('AX20261204TEST0001')
  })
})
