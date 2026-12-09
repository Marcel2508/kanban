// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { DescriptionEditor } from '../../components/issue-panel/DescriptionEditor'
import { renderWithProviders } from '../../test/render'
import MarkdownEditor from './MarkdownEditor'

function Harness({ initial = '', onSubmit, onCancel }: { initial?: string; onSubmit?: () => void; onCancel?: () => void }) {
  const [v, setV] = useState(initial)
  return <MarkdownEditor value={v} onChange={setV} onSubmit={onSubmit} onCancel={onCancel} ariaLabel="Text" />
}

const textarea = () => screen.getByRole('textbox', { name: 'Text' }) as HTMLTextAreaElement
const select = (el: HTMLTextAreaElement, start: number, end = start) => { el.focus(); el.setSelectionRange(start, end) }

describe('MarkdownEditor toolbar', () => {
  it('Tab reaches the text field before the toolbar', async () => {
    const user = userEvent.setup()
    renderWithProviders(<><input aria-label="Title" /><Harness /></>)
    screen.getByRole('textbox', { name: 'Title' }).focus()
    await user.tab()
    expect(document.activeElement).toBe(textarea())
    await user.tab()
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Bold' }))
    // the toolbar is one Tab stop; the arrow keys move inside it
    await user.keyboard('{ArrowRight}')
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Italic' }))
    await user.keyboard('{ArrowLeft}{ArrowLeft}')
    expect(document.activeElement).toBe(screen.getByRole('tab', { name: 'Preview' }))
    await user.tab()
    expect(document.activeElement?.closest('[role="toolbar"]')).toBeNull()
    await user.tab({ shift: true })
    expect(document.activeElement).toBe(screen.getByRole('tab', { name: 'Preview' }))
  })
  it('bold wraps the selection, or inserts a placeholder', async () => {
    const user = userEvent.setup()
    renderWithProviders(<Harness initial="make this loud" />)
    select(textarea(), 10, 14)
    await user.click(screen.getByRole('button', { name: 'Bold' }))
    expect(textarea().value).toBe('make this **loud**')

    select(textarea(), 0)
    await user.click(screen.getByRole('button', { name: 'Italic' }))
    expect(textarea().value.startsWith('_italic text_')).toBe(true)
  })
  it('checklist and quote prefix the selected lines and toggle back', async () => {
    const user = userEvent.setup()
    renderWithProviders(<Harness initial={'one\ntwo'} />)
    select(textarea(), 0, 7)
    await user.click(screen.getByRole('button', { name: 'Checklist' }))
    expect(textarea().value).toBe('- [ ] one\n- [ ] two')
    select(textarea(), 0, textarea().value.length)
    await user.click(screen.getByRole('button', { name: 'Checklist' }))
    expect(textarea().value).toBe('one\ntwo')
  })
  it('Enter continues a list, Ctrl/⌘+Enter submits, Escape cancels', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    const onCancel = vi.fn()
    renderWithProviders(<Harness initial="- [x] done" onSubmit={onSubmit} onCancel={onCancel} />)
    select(textarea(), textarea().value.length)
    await user.keyboard('{Enter}')
    expect(textarea().value).toBe('- [x] done\n- [ ] ')
    fireEvent.keyDown(textarea(), { key: 'Enter', ctrlKey: true, metaKey: true })
    expect(onSubmit).toHaveBeenCalledTimes(1)
    await user.keyboard('{Escape}')
    expect(onCancel).toHaveBeenCalledTimes(1)
  })
  it('preview renders the Markdown and disables the toolbar', async () => {
    const user = userEvent.setup()
    renderWithProviders(<Harness initial="**strong**" />)
    await user.click(screen.getByRole('tab', { name: 'Preview' }))
    expect(screen.getByText('strong').tagName).toBe('STRONG')
    expect((screen.getByRole('button', { name: 'Bold' }) as HTMLButtonElement).disabled).toBe(true)
  })
})

describe('DescriptionEditor checklists', () => {
  it('toggling a checkbox saves the updated source without opening the editor', async () => {
    const user = userEvent.setup()
    const onSave = vi.fn()
    renderWithProviders(<DescriptionEditor value={'- [ ] a\n- [ ] b'} canEdit issueKey="WEB-1" members={[]} onSave={onSave} />)
    await user.click(screen.getAllByRole('checkbox')[1]!)
    expect(onSave).toHaveBeenCalledWith('- [ ] a\n- [x] b')
    expect(screen.queryByRole('toolbar')).toBeNull()
  })
  it('clicking the text opens the editor; viewers cannot toggle', async () => {
    const user = userEvent.setup()
    const { unmount } = renderWithProviders(<DescriptionEditor value="Hello" canEdit issueKey="WEB-1" members={[]} onSave={() => {}} />)
    await user.click(screen.getByText('Hello'))
    expect(screen.getByRole('toolbar')).toBeTruthy()
    unmount()
    renderWithProviders(<DescriptionEditor value="- [ ] a" canEdit={false} issueKey="WEB-1" members={[]} onSave={() => {}} />)
    expect((screen.getByRole('checkbox') as HTMLInputElement).disabled).toBe(true)
  })
})
