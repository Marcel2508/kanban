// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderWithProviders } from '../../test/render'
import { ColorModeSwitch } from './ColorModeSwitch'
import { getColorMode, resolveTheme, setColorMode, THEME_COLORS } from './mode'

let prefersDark = false
beforeEach(() => {
  localStorage.clear()
  prefersDark = false
  vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('dark') && prefersDark, addEventListener() {}, removeEventListener() {} }))
})
afterEach(() => vi.unstubAllGlobals())

describe('colour mode', () => {
  it('resolves system to the OS preference', () => {
    expect(resolveTheme('system', true)).toBe('dark')
    expect(resolveTheme('system', false)).toBe('light')
    expect(resolveTheme('light', true)).toBe('light')
    expect(resolveTheme('dark', false)).toBe('dark')
  })
  it('stores the choice per device and sets data-theme; system forgets it', () => {
    setColorMode('dark')
    expect(localStorage.getItem('kanban:color-mode')).toBe('dark')
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark')
    prefersDark = true
    setColorMode('light')
    expect(document.documentElement.getAttribute('data-theme')).toBe('light')
    setColorMode('system')
    expect(localStorage.getItem('kanban:color-mode')).toBeNull()
    expect(getColorMode()).toBe('system')
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark')
  })
  it('keeps the phone status bar colour in step with the theme', () => {
    const meta = document.createElement('meta')
    meta.name = 'theme-color'
    document.head.appendChild(meta)
    setColorMode('dark')
    expect(meta.content).toBe(THEME_COLORS.dark)
    setColorMode('light')
    expect(meta.content).toBe(THEME_COLORS.light)
    meta.remove()
  })
  it('ignores unknown stored values', () => {
    localStorage.setItem('kanban:color-mode', 'sepia')
    expect(getColorMode()).toBe('system')
  })
})

describe('ColorModeSwitch', () => {
  it('shows the current mode and switches on click', async () => {
    const user = userEvent.setup()
    renderWithProviders(<ColorModeSwitch />)
    expect(screen.getByRole('radio', { name: 'Match system' }).getAttribute('aria-checked')).toBe('true')
    await user.click(screen.getByRole('radio', { name: 'Dark' }))
    expect(screen.getByRole('radio', { name: 'Dark' }).getAttribute('aria-checked')).toBe('true')
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark')
  })
})
