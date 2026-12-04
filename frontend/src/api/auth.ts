import { request } from './http'
import type { LoginRequest, LoginResponse, PublicUser } from './types'

/** Authenticates with email and password without triggering session-expired handling on 401. */
export function login(payload: LoginRequest): Promise<LoginResponse> {
  return request<LoginResponse>('/api/v1/auth/login', {
    method: 'POST',
    body: payload,
    auth: false,
  })
}

/** Fetches the currently authenticated user profile. */
export function getMe(): Promise<PublicUser> {
  return request<PublicUser>('/api/v1/auth/me')
}
