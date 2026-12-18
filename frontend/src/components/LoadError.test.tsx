// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { lazy, Suspense } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithProviders } from '../test/render'
import { LoadErrorBoundary } from './LoadError'

afterEach(() => vi.restoreAllMocks())

describe('LoadErrorBoundary', () => {
  it('shows a reload button instead of a white page when a part of the app fails to load', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const Page = lazy(() => Promise.reject(new TypeError('Failed to fetch dynamically imported module')))
    renderWithProviders(<LoadErrorBoundary><Suspense fallback={null}><Page /></Suspense></LoadErrorBoundary>)
    expect(await screen.findByText('Could not be loaded.')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Reload' })).toBeTruthy()
  })

  it('tries again when the page changes', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const Broken = lazy(() => Promise.reject(new TypeError('Failed to fetch dynamically imported module')))
    const { rerender } = renderWithProviders(<LoadErrorBoundary resetKey="/p/WEB/roadmap"><Suspense fallback={null}><Broken /></Suspense></LoadErrorBoundary>)
    expect(await screen.findByText('Could not be loaded.')).toBeTruthy()
    rerender(<LoadErrorBoundary resetKey="/p/WEB/board"><p>Board</p></LoadErrorBoundary>)
    expect(await screen.findByText('Board')).toBeTruthy()
  })

  it('shows its children otherwise', () => {
    renderWithProviders(<LoadErrorBoundary><p>Board</p></LoadErrorBoundary>)
    expect(screen.getByText('Board')).toBeTruthy()
  })
})
