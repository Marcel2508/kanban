import { describe, expect, it } from 'vitest'
import { doneLaneIds, laneTone } from './lanes'

const lanes = [
  { id: 3, position: 1, is_done: false },
  { id: 1, position: 0, is_done: false },
  { id: 2, position: 2, is_done: true },
  { id: 4, position: 1, is_done: true },
]

describe('laneTone', () => {
  it('first lane (by position, then id) is to do, done lanes are done, the rest in progress', () => {
    expect(laneTone(lanes[1], lanes)).toBe('todo')
    expect(laneTone(lanes[0], lanes)).toBe('active')
    expect(laneTone(lanes[2], lanes)).toBe('done')
  })

  it('ties on position are broken by id', () => {
    const tied = [{ id: 9, position: 0, is_done: false }, { id: 5, position: 0, is_done: false }]
    expect(laneTone(tied[1], tied)).toBe('todo')
    expect(laneTone(tied[0], tied)).toBe('active')
  })

  it('a done first lane stays done', () => {
    const only = [{ id: 1, position: 0, is_done: true }]
    expect(laneTone(only[0], only)).toBe('done')
  })

  it('does not reorder the given list', () => {
    const copy = [...lanes]
    laneTone(lanes[0], lanes)
    expect(lanes).toEqual(copy)
  })
})

describe('doneLaneIds', () => {
  it('collects the ids of done lanes', () => {
    expect([...doneLaneIds(lanes)].sort()).toEqual([2, 4])
    expect(doneLaneIds([]).size).toBe(0)
  })
})
