const MAX_TRANSFER_PAISA = 100_000_000n // 1,000,000.00 NPR
const MAX_DB_INTEGER_DIGITS = 12
const STRICT_DECIMAL_PATTERN = /^[0-9]+(?:\.[0-9]{1,2})?$/

/**
 * Parses a strict decimal string (up to 12 integer digits and 2 decimals, no signs,
 * whitespace, or leading zeros like "007.50") into BigInt minor units (paisa).
 * Never uses Number or parseFloat to avoid binary floating-point rounding drift.
 */
export function toMinorUnits(raw: string): bigint | null {
  if (!STRICT_DECIMAL_PATTERN.test(raw)) {
    return null
  }

  const dotIdx = raw.indexOf('.')
  const intPart = dotIdx >= 0 ? raw.slice(0, dotIdx) : raw
  const fracPart = dotIdx >= 0 ? raw.slice(dotIdx + 1) : ''

  if (intPart.length === 0 || intPart.length > MAX_DB_INTEGER_DIGITS) {
    return null
  }
  if (intPart.length > 1 && intPart.startsWith('0')) {
    return null
  }

  const paddedFrac = fracPart.padEnd(2, '0')
  return BigInt(intPart) * 100n + BigInt(paddedFrac)
}

/**
 * Validates a user-entered transfer amount string using the exact rules enforced
 * by the backend: positive, at most 2 decimal places, max 1,000,000.00 NPR,
 * no signs, whitespace, exponent notation, or extra leading zeros.
 * Returns null when valid or a user-facing error message when invalid.
 */
export function validateAmount(raw: string): string | null {
  if (raw === '') {
    return 'Amount is required.'
  }

  const minor = toMinorUnits(raw)
  if (minor === null) {
    return 'Amount must be a positive number with at most 2 decimal places.'
  }
  if (minor <= 0n) {
    return 'Amount must be greater than zero.'
  }
  if (minor > MAX_TRANSFER_PAISA) {
    return 'Amount must not exceed 1,000,000.00 NPR.'
  }
  return null
}

/**
 * Formats a decimal amount string with thousands separators and a currency prefix
 * using pure string manipulation (never Number or parseFloat).
 */
export function formatMoney(amount: string, currency = 'NPR'): string {
  const trimmed = amount.trim()
  if (!trimmed) {
    return `${currency} 0.00`
  }

  const negative = trimmed.startsWith('-')
  const unsigned = negative ? trimmed.slice(1) : trimmed
  const dotIdx = unsigned.indexOf('.')
  const rawInt = dotIdx >= 0 ? unsigned.slice(0, dotIdx) : unsigned
  const rawFrac = dotIdx >= 0 ? unsigned.slice(dotIdx + 1) : ''

  const intWithCommas = rawInt.replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  const frac = rawFrac.slice(0, 2).padEnd(2, '0')
  const sign = negative ? '-' : ''

  return `${currency} ${sign}${intWithCommas}.${frac}`
}

/**
 * Compares a candidate transfer amount string against an account balance string
 * in BigInt minor units for an early UI hint. The backend remains authoritative.
 */
export function exceedsBalance(amount: string, balance: string): boolean {
  const amountMinor = toMinorUnits(amount)
  const balanceMinor = toMinorUnits(balance)
  if (amountMinor === null || balanceMinor === null) {
    return false
  }
  return amountMinor > balanceMinor
}
