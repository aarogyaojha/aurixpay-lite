import { request } from './http'
import type { Beneficiary, CreateBeneficiaryRequest } from './types'

/** Lists saved beneficiaries owned by the authenticated customer. */
export function listBeneficiaries(): Promise<Beneficiary[]> {
  return request<Beneficiary[]>('/api/v1/beneficiaries')
}

/** Creates a new saved beneficiary for the authenticated customer. */
export function createBeneficiary(payload: CreateBeneficiaryRequest): Promise<Beneficiary> {
  return request<Beneficiary>('/api/v1/beneficiaries', {
    method: 'POST',
    body: payload,
  })
}

/** Deletes a saved beneficiary owned by the authenticated customer. */
export function deleteBeneficiary(id: string): Promise<void> {
  return request<void>(`/api/v1/beneficiaries/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
}
