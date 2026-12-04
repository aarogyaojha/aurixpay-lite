import type { ApiErrorEnvelope, ApiFieldError } from './types'

const requestTimeoutMs = 15_000
const timeoutMessage = 'The request timed out. Please try again.'

/**
 * Typed error thrown by the fetch wrapper for HTTP error responses and network failures.
 */
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly details: ApiFieldError[]
  readonly isNetworkError: boolean

  constructor(
    status: number,
    code: string,
    message: string,
    details: ApiFieldError[] = [],
    isNetworkError = false,
  ) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.details = details
    this.isNetworkError = isNetworkError
  }

  /** Maps field-level API validation errors into a field-to-message lookup object. */
  fieldErrorsMap(): Record<string, string> {
    const out: Record<string, string> = {}
    for (const d of this.details) {
      if (d.field && !(d.field in out)) {
        out[d.field] = d.message
      }
    }
    return out
  }
}

interface HttpClientHooks {
  getToken: () => string | null
  onUnauthorized: () => void
}

// Hooks decouple the HTTP wrapper from Pinia/Router so tests and modules avoid circular imports.
let clientHooks: HttpClientHooks = {
  getToken: () => null,
  onUnauthorized: () => {},
}

/**
 * Registers token retrieval and 401 session-expiration callbacks for all API calls.
 */
export function configureHttpClient(hooks: HttpClientHooks): void {
  clientHooks = hooks
}

/** Options supported by request(). */
export interface RequestOptions {
  method?: 'GET' | 'POST' | 'DELETE' | 'PUT' | 'PATCH'
  body?: unknown
  /** Defaults to true; set false for public endpoints such as login so 401 does not trigger redirect. */
  auth?: boolean
  signal?: AbortSignal
}

/**
 * Executes an HTTP request against the same-origin /api proxy, attaching Bearer auth,
 * parsing backend error contracts into ApiError, and triggering logout on authenticated 401s.
 */
export async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const { method = 'GET', body, auth = true, signal } = options
  const timeoutSignal = AbortSignal.timeout(requestTimeoutMs)
  const requestSignal = signal ? AbortSignal.any([signal, timeoutSignal]) : timeoutSignal
  const headers: Record<string, string> = {
    Accept: 'application/json',
  }

  if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
  }

  if (auth) {
    const token = clientHooks.getToken()
    if (token) {
      headers.Authorization = `Bearer ${token}`
    }
  }

  let response: Response
  try {
    response = await fetch(path, {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
      signal: requestSignal,
    })
  } catch {
    if (timeoutSignal.aborted) {
      throw new ApiError(0, 'NETWORK_ERROR', timeoutMessage, [], true)
    }
    throw new ApiError(
      0,
      'NETWORK_ERROR',
      'Unable to reach the server. Please verify the backend is running and try again.',
      [],
      true,
    )
  }

  if (!response.ok) {
    let code = 'HTTP_ERROR'
    let message = `Request failed with status ${response.status}`
    let details: ApiFieldError[] = []

    try {
      const parsed = (await response.json()) as Partial<ApiErrorEnvelope>
      if (parsed?.error) {
        if (typeof parsed.error.code === 'string' && parsed.error.code !== '') {
          code = parsed.error.code
        }
        if (typeof parsed.error.message === 'string' && parsed.error.message !== '') {
          message = parsed.error.message
        }
        if (Array.isArray(parsed.error.details)) {
          details = parsed.error.details
        }
      }
    } catch {
      if (timeoutSignal.aborted) {
        throw new ApiError(0, 'NETWORK_ERROR', timeoutMessage, [], true)
      }
      // Non-JSON error bodies (such as proxy 502) keep the generic fallback message.
    }

    if (response.status === 401 && auth) {
      clientHooks.onUnauthorized()
    }

    throw new ApiError(response.status, code, message, details)
  }

  if (response.status === 204) {
    return undefined as T
  }

  try {
    return (await response.json()) as T
  } catch {
    if (timeoutSignal.aborted) {
      throw new ApiError(0, 'NETWORK_ERROR', timeoutMessage, [], true)
    }
    throw new ApiError(response.status, 'INVALID_RESPONSE', 'The server returned an invalid response.')
  }
}
