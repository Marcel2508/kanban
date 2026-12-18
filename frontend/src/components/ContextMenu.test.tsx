// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ContextMenu, type MenuEntry } from './ContextMenu'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function setup(onClose = vi.fn()) {
  const ran: string[] = []
  const item = (id: string, more: object = {}) => ({ kind: 'item' as const, id, label: id, run: () => ran.push(id), ...more })
  const entries: MenuEntry[] = [
    item('Open'),
    item('Disabled', { disabled: true }),
    { kind: 'sep', id: 's' },
    { kind: 'sub', id: 'prio', label: 'Priority', items: [item('High', { checked: false }), item('Low', { checked: true })] },
    { kind: 'sub', id: 'who', label: 'Assignee', searchable: true, searchPlaceholder: 'Find', empty: 'Nobody', items: [item('Anna', { hint: '@anna' }), item('Ben', { hint: '@ben' })] },
  ]
  render(<ContextMenu x={10} y={10} label="WEB-1" entries={entries} onClose={onClose} />)
  return { ran, onClose, menu: screen.getByRole('menu', { name: 'WEB-1' }) }
}

const key = (el: Element, k: string) => fireEvent.keyDown(el, { key: k })

describe('ContextMenu', () => {
  it('starts with nothing highlighted, skips separators and disabled entries, runs with Enter and closes', () => {
    const { ran, onClose, menu } = setup()
    expect(document.activeElement).toBe(menu)
    expect(document.querySelector('.menu-item.sel')).toBeNull()
    key(menu, 'Enter') // nothing chosen yet
    expect(onClose).not.toHaveBeenCalled()
    key(menu, 'ArrowDown') // the first entry
    key(menu, 'ArrowDown') // over "Disabled" and the separator to "Priority"
    expect(screen.getByRole('menuitem', { name: 'Priority' }).className).toContain('sel')
    key(menu, 'ArrowUp')
    key(menu, 'Enter')
    expect(ran).toEqual(['Open'])
    expect(onClose).toHaveBeenCalled()
  })

  it('opens a submenu with → or a click, marks the current choice, ← goes back', async () => {
    const { ran, menu } = setup()
    key(menu, 'ArrowDown')
    key(menu, 'ArrowDown')
    key(menu, 'ArrowRight')
    const sub = await screen.findByRole('menu', { name: 'Priority' })
    expect(screen.getByRole('menuitemradio', { name: 'Low' }).getAttribute('aria-checked')).toBe('true')
    key(sub, 'ArrowLeft')
    expect(screen.queryByRole('menu', { name: 'Priority' })).toBeNull()
    fireEvent.click(screen.getByRole('menuitem', { name: 'Priority' }))
    fireEvent.click(screen.getByRole('menuitemradio', { name: 'High' }))
    expect(ran).toEqual(['High'])
  })

  it('filters a searchable submenu', async () => {
    const { ran } = setup()
    fireEvent.click(screen.getByRole('menuitem', { name: 'Assignee' }))
    const box = screen.getByPlaceholderText('Find')
    fireEvent.change(box, { target: { value: 'be' } })
    expect(screen.queryByRole('menuitem', { name: /Anna/ })).toBeNull()
    key(box, 'Escape') // clears the filter first
    expect((box as HTMLInputElement).value).toBe('')
    expect(screen.getByRole('menu', { name: 'Assignee' })).toBeTruthy()
    fireEvent.change(box, { target: { value: 'be' } })
    key(box, 'Enter')
    expect(ran).toEqual(['Ben'])
  })

  it('chooses with Enter what the pointer highlighted in the open submenu', () => {
    const { ran, menu } = setup()
    fireEvent.mouseOver(screen.getByRole('menuitem', { name: 'Priority' }))
    fireEvent.mouseOver(screen.getByRole('menuitemradio', { name: 'High' }))
    key(menu, 'Enter')
    expect(ran).toEqual(['High'])
  })

  it('switches an open submenu only after the pointer rests on another entry (on its way into the submenu)', () => {
    vi.useFakeTimers()
    try {
      setup()
      fireEvent.mouseOver(screen.getByRole('menuitem', { name: 'Priority' }))
      expect(screen.getByRole('menu', { name: 'Priority' })).toBeTruthy()
      fireEvent.mouseOver(screen.getByRole('menuitem', { name: 'Assignee' }))
      expect(screen.getByRole('menu', { name: 'Priority' })).toBeTruthy()
      act(() => { vi.advanceTimersByTime(250) })
      expect(screen.queryByRole('menu', { name: 'Priority' })).toBeNull()
      expect(screen.getByRole('menu', { name: 'Assignee' })).toBeTruthy()
    } finally {
      vi.useRealTimers()
    }
  })

  it('does not run disabled entries', () => {
    const { ran } = setup()
    fireEvent.click(screen.getByRole('menuitem', { name: 'Disabled' }))
    expect(ran).toEqual([])
  })

  it('closes with Escape, a pointer down outside and scrolling', () => {
    let r = setup()
    key(r.menu, 'Escape')
    expect(r.onClose).toHaveBeenCalledTimes(1)
    r.onClose.mockClear()
    act(() => { document.body.dispatchEvent(new Event('pointerdown', { bubbles: true })) })
    expect(r.onClose).toHaveBeenCalled()
    cleanup()
    r = setup(vi.fn())
    act(() => { window.dispatchEvent(new Event('scroll')) })
    expect(r.onClose).toHaveBeenCalled()
  })
})
