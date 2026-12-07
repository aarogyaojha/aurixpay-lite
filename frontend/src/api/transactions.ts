import { request } from './http'
import type { HistoryPageResponse, Transaction, TransferRequest } from './types'

/** Submits a fund transfer to a saved beneficiary. */
export function createTransfer(payload: TransferRequest): Promise<Transaction> {
  return request<Transaction>('/api/v1/transfers', {
    method: 'POST',
    body: payload,
  })
}

/** Fetches a paginated slice of the customer's transaction history, optionally filtered by q. */
export function listTransactions(
  page: number,
  pageSize: number,
  q?: string,
): Promise<HistoryPageResponse> {
  const params = new URLSearchParams({
    page: String(page),
    pageSize: String(pageSize),
  })
  const trimmed = q?.trim()
  if (trimmed) {
    params.set('q', trimmed)
  }
  return request<HistoryPageResponse>(`/api/v1/transactions?${params.toString()}`)
}
