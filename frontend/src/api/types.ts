/** Role assigned to an AurixPay Lite user account. */
export type UserRole = 'customer' | 'staff'

/** Authenticated user profile returned by login and /auth/me. */
export interface PublicUser {
  id: string
  fullName: string
  email: string
  role: UserRole
}

/** Credentials payload sent to POST /api/v1/auth/login. */
export interface LoginRequest {
  email: string
  password: string
}

/** Response returned on successful login. */
export interface LoginResponse {
  accessToken: string
  tokenType: 'Bearer'
  expiresIn: number
  user: PublicUser
}

/** Lifecycle status of a transaction row. */
export type TransactionStatus = 'completed' | 'flagged' | 'approved'

/** Summary transaction item returned inside the customer dashboard. */
export interface RecentTransaction {
  id: string
  reference: string
  beneficiaryId: string | null
  beneficiaryName: string
  beneficiaryAccountNumber: string
  amount: string
  note: string | null
  status: TransactionStatus
  createdAt: string
}

/** Customer dashboard snapshot returned by GET /api/v1/dashboard. */
export interface DashboardResponse {
  accountNumber: string
  currency: string
  balance: string
  recentTransactions: RecentTransaction[]
}

/** Saved external beneficiary owned by the current customer. */
export interface Beneficiary {
  id: string
  name: string
  accountNumber: string
  bankName: string
  createdAt: string
}

/** Request payload for POST /api/v1/beneficiaries. */
export interface CreateBeneficiaryRequest {
  name: string
  accountNumber: string
  bankName: string
}

/** Request payload for POST /api/v1/transfers. */
export interface TransferRequest {
  beneficiaryId: string
  amount: string
  note?: string
}

/** Full transaction record returned by POST /api/v1/transfers and history queries. */
export interface Transaction {
  id: string
  reference: string
  fromAccountId: string
  beneficiaryId: string | null
  beneficiaryName: string
  beneficiaryAccountNumber: string
  amount: string
  note: string | null
  status: TransactionStatus
  createdAt: string
}

/** Paginated transaction list returned by GET /api/v1/transactions. */
export interface HistoryPageResponse {
  items: Transaction[]
  page: number
  pageSize: number
  total: number
}

/** Allowed target statuses for staff review actions. */
export type StaffReviewStatus = 'flagged' | 'approved'

/** Transaction row enriched with customer info for staff review. */
export interface StaffTransaction {
  id: string
  reference: string
  customerName: string
  customerEmail: string
  beneficiaryName: string
  beneficiaryAccountNumber: string
  amount: string
  status: TransactionStatus
  reviewedAt: string | null
  createdAt: string
}

/** Paginated transaction list returned by GET /api/v1/staff/transactions. */
export interface StaffHistoryPageResponse {
  items: StaffTransaction[]
  page: number
  pageSize: number
  total: number
}

/** Request payload for PATCH /api/v1/staff/transactions/:id/status. */
export interface UpdateTransactionStatusRequest {
  status: StaffReviewStatus
}

/** Single field validation message returned by the backend error contract. */
export interface ApiFieldError {
  field: string
  message: string
}

/** Canonical error envelope returned by account-service. */
export interface ApiErrorEnvelope {
  error: {
    code: string
    message: string
    details?: ApiFieldError[]
  }
}
