import { describe, expect, it } from 'vitest'
import { exceedsBalance, formatMoney, toMinorUnits, validateAmount } from '../money'

describe('money utils', () => {
  describe('validateAmount and toMinorUnits (valid amounts)', () => {
    it.each([
      { input: '1250.50', minor: 125050n },
      { input: '1250.5', minor: 125050n },
      { input: '100', minor: 10000n },
      { input: '0.01', minor: 1n },
      { input: '0.50', minor: 50n },
      { input: '1000000.00', minor: 100_000_000n },
      { input: '1000000', minor: 100_000_000n },
    ])('accepts $input as $minor minor units', ({ input, minor }) => {
      expect(toMinorUnits(input)).toBe(minor)
      expect(validateAmount(input)).toBeNull()
    })
  })

  describe('validateAmount and toMinorUnits (invalid amounts)', () => {
    it.each([
      { input: '', minor: null },
      { input: '0', minor: 0n },
      { input: '0.00', minor: 0n },
      { input: '1000000.01', minor: 100_000_001n },
      { input: '-5', minor: null },
      { input: '+10.00', minor: null },
      { input: '10.999', minor: null },
      { input: '1e3', minor: null },
      { input: '1E3', minor: null },
      { input: ' 10.00', minor: null },
      { input: '10.00 ', minor: null },
      { input: '10 .00', minor: null },
      { input: '1,000.00', minor: null },
      { input: '.50', minor: null },
      { input: '10.', minor: null },
      { input: '007.50', minor: null },
      { input: '00.50', minor: null },
      { input: '01', minor: null },
      { input: 'abc', minor: null },
    ])('rejects $input', ({ input, minor }) => {
      expect(toMinorUnits(input)).toBe(minor)
      const err = validateAmount(input)
      expect(err).not.toBeNull()
      expect(err?.length).toBeGreaterThan(0)
    })
  })

  describe('formatMoney', () => {
    it.each([
      { amount: '0.00', currency: 'NPR', want: 'NPR 0.00' },
      { amount: '50', currency: 'NPR', want: 'NPR 50.00' },
      { amount: '1250.5', currency: 'NPR', want: 'NPR 1,250.50' },
      { amount: '50000.00', currency: 'NPR', want: 'NPR 50,000.00' },
      { amount: '1000000.00', currency: 'NPR', want: 'NPR 1,000,000.00' },
      { amount: '999999999999.99', currency: 'NPR', want: 'NPR 999,999,999,999.99' },
    ])('formats $amount as $want', ({ amount, currency, want }) => {
      expect(formatMoney(amount, currency)).toBe(want)
    })
  })

  describe('exceedsBalance', () => {
    it.each([
      { amount: '500.01', balance: '500.00', want: true },
      { amount: '500.00', balance: '500.00', want: false },
      { amount: '499.99', balance: '500.00', want: false },
      { amount: '1000000.00', balance: '999999.99', want: true },
      { amount: 'invalid', balance: '500.00', want: false },
      { amount: '10.00', balance: 'invalid', want: false },
    ])('compares $amount against $balance -> $want', ({ amount, balance, want }) => {
      expect(exceedsBalance(amount, balance)).toBe(want)
    })
  })
})
