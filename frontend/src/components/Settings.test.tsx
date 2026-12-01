// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { renderWithProviders } from '../test/render'
import { PageTabs, type TabDef } from './Settings'

type Id = 'general' | 'lanes' | 'secret' | 'members'
const TABS: TabDef<Id>[] = [
  { id: 'general', label: 'General' },
  { id: 'lanes', label: 'Lanes' },
  { id: 'secret', label: 'Secret', hidden: true },
  { id: 'members', label: 'Members' },
]

function Tabs() {
  const [cur, setCur] = useState<Id>('general')
  return <PageTabs tabs={TABS} current={cur} onChange={setCur} />
}

describe('PageTabs', () => {
  it('is one tab stop; arrow keys, Home and End move between the visible tabs and open them', () => {
    renderWithProviders(<Tabs />)
    const tabs = screen.getAllByRole('tab')
    expect(tabs.map((t) => t.textContent)).toEqual(['General', 'Lanes', 'Members'])
    expect(tabs.map((t) => t.tabIndex)).toEqual([0, -1, -1])
    tabs[0]!.focus()
    fireEvent.keyDown(tabs[0]!, { key: 'ArrowRight' })
    expect(screen.getByRole('tab', { selected: true }).textContent).toBe('Lanes')
    expect(document.activeElement).toBe(screen.getByRole('tab', { name: 'Lanes' }))
    fireEvent.keyDown(document.activeElement!, { key: 'ArrowRight' }) // skips the hidden tab
    expect(screen.getByRole('tab', { selected: true }).textContent).toBe('Members')
    fireEvent.keyDown(document.activeElement!, { key: 'ArrowRight' }) // wraps around
    expect(screen.getByRole('tab', { selected: true }).textContent).toBe('General')
    fireEvent.keyDown(document.activeElement!, { key: 'End' })
    expect(screen.getByRole('tab', { selected: true }).textContent).toBe('Members')
    fireEvent.keyDown(document.activeElement!, { key: 'ArrowLeft' })
    expect(screen.getByRole('tab', { selected: true }).textContent).toBe('Lanes')
    fireEvent.keyDown(document.activeElement!, { key: 'Home' })
    expect(screen.getByRole('tab', { selected: true }).textContent).toBe('General')
    expect(screen.getAllByRole('tab').map((t) => t.tabIndex)).toEqual([0, -1, -1])
  })

  it('fades the edge where more tabs are scrolled out of view', () => {
    renderWithProviders(<Tabs />)
    const bar = screen.getByRole('tablist')
    expect(bar.className).not.toMatch(/more-/)
    Object.defineProperty(bar, 'clientWidth', { configurable: true, value: 200 })
    Object.defineProperty(bar, 'scrollWidth', { configurable: true, value: 500 })
    fireEvent.scroll(bar)
    expect(bar.className).toContain('more-r')
    expect(bar.className).not.toContain('more-l')
    bar.scrollLeft = 300
    fireEvent.scroll(bar)
    expect(bar.className).toContain('more-l')
    expect(bar.className).not.toContain('more-r')
  })
})
