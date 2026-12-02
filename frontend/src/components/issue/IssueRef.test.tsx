// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { useLocation } from 'react-router'
import { describe, expect, it } from 'vitest'
import { renderWithProviders } from '../../test/render'
import { IssueRef } from './IssueRef'

const Where = () => { const l = useLocation(); return <output>{l.pathname + l.search}</output> }

describe('IssueRef', () => {
  it('keeps the browser behaviour for modifier clicks, opens in place on a plain click', () => {
    renderWithProviders(<><IssueRef issueKey="WEB-2" /><Where /></>, { route: '/p/WEB/board' })
    const a = screen.getByRole('link', { name: 'WEB-2' })
    for (const mod of [{ metaKey: true }, { ctrlKey: true }, { shiftKey: true }]) {
      expect(fireEvent.click(a, mod)).toBe(true) // default not prevented
      expect(screen.getByRole('status').textContent).toBe('/p/WEB/board')
    }
    expect(fireEvent.click(a)).toBe(false)
    expect(screen.getByRole('status').textContent).toBe('/p/WEB/board?issue=WEB-2')
  })
  it('goes to the issue page for another project', () => {
    renderWithProviders(<><IssueRef issueKey="OPS-7" /><Where /></>, { route: '/p/WEB/board' })
    fireEvent.click(screen.getByRole('link', { name: 'OPS-7' }))
    expect(screen.getByRole('status').textContent).toBe('/i/OPS-7')
  })
})
