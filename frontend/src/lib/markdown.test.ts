import { describe, expect, it } from 'vitest'
import { highlightMentions, isAttachmentImage } from './markdown'

describe('isAttachmentImage', () => {
  it.each([
    ['/api/attachments/12', true],
    ['/api/attachments/12?inline=1', true],
    ['/api/attachments/12?inline=0', false],
    ['/api/attachments/abc', false],
    ['https://example.com/api/attachments/12', false],
    ['/api/attachments/12/../../me', false],
  ])('%s → %s', (src, ok) => expect(isAttachmentImage(src)).toBe(ok))
})

describe('highlightMentions', () => {
  it.each([
    ['hi @anna', 'hi **@anna**'],
    ['@anna.schmidt, see this', '**@anna.schmidt**, see this'],
    ['(@bob)', '(**@bob**)'],
    // not e-mail addresses, not already emphasised, not single letters
    ['mail anna@example.com', 'mail anna@example.com'],
    ['**@anna**', '**@anna**'],
    ['@a', '@a'],
    // never inside code
    ['`@anna` and @anna', '`@anna` and **@anna**'],
    ['```\n@anna\n```\n@bob', '```\n@anna\n```\n**@bob**'],
    ['```\n@anna unclosed', '```\n@anna unclosed'],
  ])('%j → %j', (text, out) => expect(highlightMentions(text)).toBe(out))
})
