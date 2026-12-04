import { request } from './http'
import type { DashboardResponse } from './types'

/** Fetches the customer's account balance and last 5 transactions. */
export function getDashboard(): Promise<DashboardResponse> {
  return request<DashboardResponse>('/api/v1/dashboard')
}
