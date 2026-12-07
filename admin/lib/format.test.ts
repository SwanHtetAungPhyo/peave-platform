import { expect, test } from 'bun:test'

import { fromLocalInput, keyStatus, parseModels, toLocalInput } from './format'

test('a revoked key stays revoked after it expires', () => {
  const now = new Date('2026-06-01T00:00:00Z')
  expect(keyStatus({}, now)).toBe('active')
  expect(keyStatus({ expires_at: '2026-06-02T00:00:00Z' }, now)).toBe('active')
  expect(keyStatus({ expires_at: '2026-06-01T00:00:00Z' }, now)).toBe('expired')
  expect(keyStatus({ expires_at: '2026-01-01T00:00:00Z', revoked_at: '2026-01-01T00:00:00Z' }, now)).toBe('revoked')
})

test('an expiry survives the trip through the form', () => {
  expect(fromLocalInput(toLocalInput('2027-03-04T05:06:00.000Z'))).toBe('2027-03-04T05:06:00.000Z')
  expect(fromLocalInput(toLocalInput(undefined))).toBeUndefined()
})

test('models are trimmed and unique', () => {
  expect(parseModels(' a\nb, a\n\n')).toEqual(['a', 'b'])
  expect(parseModels('')).toEqual([])
})
