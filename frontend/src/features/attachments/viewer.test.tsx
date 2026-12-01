// @vitest-environment jsdom
import { act, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Attachment } from '../../api'
import { renderWithProviders } from '../../test/render'
import { AttachmentViewerHost } from './AttachmentViewer'
import { attachmentItem, markdownImageItem, openViewer, viewerKind } from './viewer'

const att = (p: Partial<Attachment>): Attachment => ({ id: 1, user_id: 1, user_name: 'Anna', filename: 'shot.png', mime: 'image/png', size: 2048, created_at: '2026-01-01T00:00:00Z', ...p })

afterEach(() => vi.unstubAllGlobals())

describe('viewerKind', () => {
  it('maps MIME types to previews (only types the server serves inline)', () => {
    expect(viewerKind('image/png')).toBe('image')
    expect(viewerKind('image/svg+xml')).toBe('file')
    // the server serves only these images inline; iPhone photos (HEIC), TIFF and BMP are downloads
    for (const m of ['image/jpeg', 'image/gif', 'image/webp', 'image/avif']) expect(viewerKind(m)).toBe('image')
    for (const m of ['image/heic', 'image/tiff', 'image/bmp']) expect(viewerKind(m)).toBe('file')
    expect(viewerKind('video/mp4')).toBe('video')
    expect(viewerKind('video/x-msvideo')).toBe('file')
    expect(viewerKind('audio/mpeg')).toBe('audio')
    expect(viewerKind('application/pdf')).toBe('pdf')
    expect(viewerKind('text/plain')).toBe('text')
    expect(viewerKind('application/zip')).toBe('file')
  })
  it('builds inline and download URLs', () => {
    expect(attachmentItem(att({ id: 7 }))).toMatchObject({ url: '/api/attachments/7?inline=1', downloadUrl: '/api/attachments/7', kind: 'image' })
    expect(attachmentItem(att({ id: 8, mime: 'application/zip', filename: 'a.zip' }))).toMatchObject({ url: '/api/attachments/8', kind: 'file' })
    expect(markdownImageItem('/api/attachments/9?inline=1', 'Screenshot')).toMatchObject({ filename: 'Screenshot', downloadUrl: '/api/attachments/9' })
  })
})

describe('AttachmentViewerHost', () => {
  const items = [att({ id: 1, filename: 'shot.png' }), att({ id: 2, filename: 'clip.mp4', mime: 'video/mp4' }), att({ id: 3, filename: 'data.zip', mime: 'application/zip' })].map(attachmentItem)

  it('opens an image, steps through attachments with the arrow keys and closes on Escape', async () => {
    const user = userEvent.setup()
    renderWithProviders(<AttachmentViewerHost />)
    act(() => { openViewer(items, 0) })
    const dialog = await screen.findByRole('dialog', { name: 'shot.png' })
    expect(dialog.querySelector('img')?.getAttribute('src')).toBe('/api/attachments/1?inline=1')
    expect(dialog.textContent).toContain('1 of 3')
    await user.keyboard('{ArrowRight}')
    const video = screen.getByRole('dialog', { name: 'clip.mp4' }).querySelector('video')
    expect(video?.getAttribute('src')).toBe('/api/attachments/2?inline=1')
    await user.keyboard('{ArrowRight}')
    expect(screen.getByRole('dialog', { name: 'data.zip' }).textContent).toContain('no preview')
    expect(screen.getAllByRole('link', { name: /Download/ })[0].getAttribute('href')).toBe('/api/attachments/3')
    await user.keyboard('{ArrowRight}') // wraps around
    expect(screen.getByRole('dialog', { name: 'shot.png' })).toBeTruthy()
    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('closes with the close button and does not swallow keys afterwards', async () => {
    const user = userEvent.setup()
    const outer = vi.fn()
    window.addEventListener('keydown', outer)
    renderWithProviders(<AttachmentViewerHost />)
    act(() => { openViewer([items[0]]) })
    await user.click(await screen.findByRole('button', { name: 'Close' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    await user.keyboard('{Escape}')
    expect(outer).toHaveBeenCalled()
    window.removeEventListener('keydown', outer)
  })

  it('shows plain text files', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('hello\nworld', { status: 200 })))
    renderWithProviders(<AttachmentViewerHost />)
    act(() => { openViewer([attachmentItem(att({ id: 4, filename: 'notes.txt', mime: 'text/plain' }))]) })
    await waitFor(() => expect(screen.getByRole('dialog').querySelector('pre')?.textContent).toBe('hello\nworld'))
  })

  it('reports false when no viewer is mounted', () => {
    expect(openViewer(items)).toBe(false)
  })
})
