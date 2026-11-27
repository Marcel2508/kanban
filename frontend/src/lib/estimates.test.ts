import { describe, expect, it } from 'vitest'
import { estimateUnit, formatEstimate, parseEstimate, sumEstimates } from './estimates'

describe('estimates', () => {
  it('formats with the project unit', () => {
    expect(formatEstimate(5, 'points')).toBe('5 SP')
    expect(formatEstimate(8, 'hours')).toBe('8 h')
    expect(formatEstimate(5, 'none')).toBe('')
    expect(formatEstimate(null, 'points')).toBe('')
    expect(estimateUnit('hours')).toBe('h')
  })
  it('parses user input, accepting a decimal comma', () => {
    expect(parseEstimate('3')).toBe(3)
    expect(parseEstimate(' 2,5 ')).toBe(2.5)
    expect(parseEstimate('0')).toBe(0)
    expect(parseEstimate('1.234')).toBe(1.23)
  })
  it('rejects empty, invalid and out-of-range input', () => {
    expect(parseEstimate('')).toBeNull()
    expect(parseEstimate('   ')).toBeNull()
    expect(parseEstimate('abc')).toBeNull()
    expect(parseEstimate('-1')).toBeNull()
    expect(parseEstimate('10000')).toBeNull()
  })
  it('sums estimates, treating missing ones as 0', () => {
    expect(sumEstimates([{ estimate: 3 }, { estimate: null }, { estimate: 2.5 }])).toBe(5.5)
    expect(sumEstimates([])).toBe(0)
  })
})
