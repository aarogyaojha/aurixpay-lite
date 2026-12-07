import { request } from './http'
import type {
  StaffHistoryPageResponse,
  StaffReviewStatus,
  StaffTransaction,
  TransactionStatus,
  UpdateTransactionStatusRequest,
} from './types'

export interface StaffTransactionFilters {
  status?: TransactionStatus | ''
  from?: string
  to?: string
  minAmount?: string
  maxAmount?: string
  page: number
  pageSize: number
}

/** Fetches a filtered, paginated slice of all transactions for staff review. */
export function listStaffTransactions(
  filters: StaffTransactionFilters,
): Promise<StaffHistoryPageResponse> {
  const params = new URLSearchParams({
    page: String(filters.page),
    pageSize: String(filters.pageSize),
  })
  if (filters.status) params.set('status', filters.status)
  if (filters.from) params.set('from', filters.from)
  if (filters.to) params.set('to', filters.to)
  if (filters.minAmount) params.set('minAmount', filters.minAmount)
  if (filters.maxAmount) params.set('maxAmount', filters.maxAmount)

  return request<StaffHistoryPageResponse>(`/api/v1/staff/transactions?${params.toString()}`)
}

/** Updates a transaction's review status to flagged or approved. */
export function updateStaffTransactionStatus(
  id: string,
  status: StaffReviewStatus,
): Promise<StaffTransaction> {
  const payload: UpdateTransactionStatusRequest = { status }
  return request<StaffTransaction>(`/api/v1/staff/transactions/${encodeURIComponent(id)}/status`, {
    method: 'PATCH',
    body: payload,
  })
}
