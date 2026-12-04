import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, configureHttpClient, request } from '../http'

describe('http client', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    configureHttpClient({ getToken: () => null, onUnauthorized: () => {} })
  })

  it('attaches Bearer token on authenticated calls and returns parsed JSON', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(
      new Response(JSON.stringify({ status: 'ok' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    configureHttpClient({
      getToken: () => 'jwt-token-123',
      onUnauthorized: () => {},
    })

    const data = await request<{ status: string }>('/api/v1/dashboard')
    expect(data.status).toBe('ok')
    expect(fetchMock).toHaveBeenCalledTimes(1)

    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect((init.headers as Record<string, string>).Authorization).toBe('Bearer jwt-token-123')
  })

  it('parses backend error contract into ApiError with field details', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(
      new Response(
        JSON.stringify({
          error: {
            code: 'VALIDATION_FAILED',
            message: 'invalid beneficiary request',
            details: [{ field: 'accountNumber', message: 'accountNumber must be 8 to 20 digits' }],
          },
        }),
        { status: 400, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    await expect(request('/api/v1/beneficiaries', { method: 'POST', body: {} })).rejects.toSatisfy(
      (err: unknown) => {
        if (!(err instanceof ApiError)) return false
        expect(err.status).toBe(400)
        expect(err.code).toBe('VALIDATION_FAILED')
        expect(err.message).toBe('invalid beneficiary request')
        expect(err.fieldErrorsMap()).toEqual({
          accountNumber: 'accountNumber must be 8 to 20 digits',
        })
        return true
      },
    )
  })

  it('calls onUnauthorized on 401 for authenticated requests but not for auth: false', async () => {
    const onUnauthorized = vi.fn<() => void>()
    configureHttpClient({
      getToken: () => 'expired-token',
      onUnauthorized,
    })

    const fetchMock = vi.fn<typeof fetch>().mockImplementation(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            error: { code: 'UNAUTHORIZED', message: 'invalid or expired token' },
          }),
          { status: 401, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    await expect(request('/api/v1/auth/login', { method: 'POST', auth: false })).rejects.toThrow(
      ApiError,
    )
    expect(onUnauthorized).not.toHaveBeenCalled()

    await expect(request('/api/v1/dashboard')).rejects.toThrow(ApiError)
    expect(onUnauthorized).toHaveBeenCalledTimes(1)
  })

  it('handles network failures cleanly as ApiError with isNetworkError=true', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>().mockRejectedValue(new TypeError('Failed to fetch')),
    )

    await expect(request('/api/v1/dashboard')).rejects.toSatisfy((err: unknown) => {
      if (!(err instanceof ApiError)) return false
      expect(err.isNetworkError).toBe(true)
      expect(err.code).toBe('NETWORK_ERROR')
      expect(err.message).toContain('Unable to reach the server')
      return true
    })
  })
})
