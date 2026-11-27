// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderWithProviders } from '../../test/render'
import { Markdown } from './Markdown'

const SRC = ['# Title', '', '- [ ] first', '- [x] second', '', '```', '- [ ] code, not a task', '```', '', '- [ ] third'].join('\n')

describe('Markdown', () => {
  it('renders GFM and makes task checkboxes clickable with their source index', async () => {
    const user = userEvent.setup()
    const onToggle = vi.fn()
    renderWithProviders(<Markdown text={SRC} onToggleTask={onToggle} />)
    expect(screen.getByRole('heading', { name: 'Title' })).toBeTruthy()
    const boxes = screen.getAllByRole('checkbox') as HTMLInputElement[]
    expect(boxes.map((b) => b.checked)).toEqual([false, true, false])
    await user.click(boxes[1]!)
    expect(onToggle).toHaveBeenLastCalledWith(1, false)
    await user.click(boxes[2]!)
    expect(onToggle).toHaveBeenLastCalledWith(2, true)
  })
  it('keeps checkboxes read-only without a handler', () => {
    renderWithProviders(<Markdown text={SRC} />)
    for (const b of screen.getAllByRole('checkbox') as HTMLInputElement[]) expect(b.disabled).toBe(true)
  })
  it('does not render raw HTML or javascript: links', () => {
    const { container } = renderWithProviders(<Markdown text={'<b>bold</b> [x](javascript:alert(1))'} />)
    expect(container.querySelector('b')).toBeNull()
    expect(container.querySelector('a')?.getAttribute('href') ?? '').not.toContain('javascript:')
  })
})
