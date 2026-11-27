import { describe, expect, it } from 'vitest'
import { attachmentMarkdown, continueList, findTasks, indentLines, insertLink, setTask, toggleLinePrefix, wrap } from './markdown'

describe('findTasks / setTask', () => {
  const src = [
    '- [ ] one',
    '  - [x] nested two',
    '```',
    '- [ ] in code, ignored',
    '```',
    '1. [ ] three',
    '> - [X] quoted four',
    '- [ ]no space → not a task',
    '* [ ] five',
    '~~~md',
    '* [x] fenced tilde, ignored',
    '~~~',
    '+ [ ]\ttab six',
  ].join('\n')

  it('finds tasks in document order and skips fenced code', () => {
    const t = findTasks(src)
    expect(t.map((x) => x.checked)).toEqual([false, true, false, true, false, false])
    expect(t.map((x) => src[x.offset])).toEqual([' ', 'x', ' ', 'X', ' ', ' '])
  })

  it('toggles exactly the indexed checkbox', () => {
    const on = setTask(src, 2, true)
    expect(on.split('\n')[5]).toBe('1. [x] three')
    expect(on.split('\n')[3]).toBe('- [ ] in code, ignored')
    const off = setTask(src, 1, false)
    expect(off.split('\n')[1]).toBe('  - [ ] nested two')
    expect(setTask(src, 5, true).split('\n')[12]).toBe('+ [x]\ttab six')
  })

  it('leaves text unchanged for an unknown index', () => {
    expect(setTask(src, 99, true)).toBe(src)
  })

  it('ignores empty task items like GFM does', () => {
    expect(findTasks('- [ ] \n- [ ]\n- [ ] x')).toHaveLength(1)
  })

  it('handles an unterminated fence as code until the end', () => {
    expect(findTasks('- [ ] a\n```\n- [ ] b')).toHaveLength(1)
  })
})

describe('continueList', () => {
  it('continues bullets, numbers and checklists', () => {
    const v = '- foo'
    expect(continueList(v, v.length)).toEqual({ value: '- foo\n- ', start: 8, end: 8 })
    const n = '9. foo'
    expect(continueList(n, n.length)!.value).toBe('9. foo\n10. ')
    const t = '  - [x] done'
    expect(continueList(t, t.length)!.value).toBe('  - [x] done\n  - [ ] ')
    const q = '> - a'
    expect(continueList(q, q.length)!.value).toBe('> - a\n> - ')
  })

  it('ends the list on an empty item', () => {
    expect(continueList('- a\n- ', 6)).toEqual({ value: '- a\n', start: 4, end: 4 })
    expect(continueList('- a\n  - [ ] ', 12)!.value).toBe('- a\n  ')
  })

  it('continues and ends quotes', () => {
    expect(continueList('> hi', 4)!.value).toBe('> hi\n> ')
    expect(continueList('> hi\n> ', 7)!.value).toBe('> hi\n')
  })

  it('splits the item at the caret', () => {
    expect(continueList('- foobar', 5)!.value).toBe('- foo\n- bar')
  })

  it('returns null outside lists', () => {
    expect(continueList('plain text', 5)).toBeNull()
    expect(continueList('-not a list', 3)).toBeNull()
  })
})

describe('toolbar transforms', () => {
  it('wraps a selection or inserts a placeholder', () => {
    expect(wrap('a word b', 2, 6, '**', '**', 'bold')).toEqual({ value: 'a **word** b', start: 4, end: 8 })
    expect(wrap('ab', 1, 1, '_', '_', 'text')).toEqual({ value: 'a_text_b', start: 2, end: 6 })
  })

  it('unwraps an already wrapped selection', () => {
    expect(wrap('a **word** b', 4, 8, '**', '**', 'x')).toEqual({ value: 'a word b', start: 2, end: 6 })
  })

  it('toggles bullet / numbered / task / quote prefixes on all lines', () => {
    const v = 'one\ntwo'
    expect(toggleLinePrefix(v, 0, v.length, 'bullet').value).toBe('- one\n- two')
    expect(toggleLinePrefix(v, 0, v.length, 'numbered').value).toBe('1. one\n2. two')
    expect(toggleLinePrefix(v, 0, v.length, 'task').value).toBe('- [ ] one\n- [ ] two')
    expect(toggleLinePrefix(v, 0, v.length, 'quote').value).toBe('> one\n> two')
    expect(toggleLinePrefix('- one\n- two', 0, 11, 'bullet').value).toBe('one\ntwo')
    expect(toggleLinePrefix('- [ ] one', 0, 9, 'task').value).toBe('one')
    // switching list type replaces the old marker
    expect(toggleLinePrefix('- one', 0, 5, 'task').value).toBe('- [ ] one')
    expect(toggleLinePrefix('1. one', 0, 6, 'bullet').value).toBe('- one')
  })

  it('places the caret after the new prefix for an empty selection', () => {
    expect(toggleLinePrefix('', 0, 0, 'task')).toEqual({ value: '- [ ] ', start: 6, end: 6 })
  })

  it('inserts links using the selection as label or URL', () => {
    expect(insertLink('see docs', 4, 8, 'Link')).toEqual({ value: 'see [docs](https://)', start: 11, end: 19 })
    expect(insertLink('x https://a.de', 2, 14, 'Link').value).toBe('x [Link](https://a.de)')
    expect(insertLink('', 0, 0, 'Link')).toEqual({ value: '[Link](https://)', start: 1, end: 5 })
  })

  it('indents and outdents list lines only', () => {
    expect(indentLines('- a\n- b', 0, 7, false)!.value).toBe('  - a\n  - b')
    expect(indentLines('  - a', 2, 2, true)).toEqual({ value: '- a', start: 0, end: 0 })
    expect(indentLines('plain', 0, 0, false)).toBeNull()
  })
})

describe('attachmentMarkdown', () => {
  it('inlines raster images, links everything else', () => {
    expect(attachmentMarkdown({ id: 7, filename: 'shot.png', mime: 'image/png' })).toBe('![shot.png](/api/attachments/7?inline=1)')
    expect(attachmentMarkdown({ id: 8, filename: 'a.svg', mime: 'image/svg+xml' })).toBe('[a.svg](/api/attachments/8)')
    expect(attachmentMarkdown({ id: 9, filename: 'x]y.pdf', mime: 'application/pdf' })).toBe('[xy.pdf](/api/attachments/9)')
  })
})

describe('upload placeholders', () => {
  it('replaces, detects and strips placeholders', async () => {
    const { replacePlaceholder, hasPlaceholder, stripPlaceholders, uploadPlaceholder } = await import('./markdown')
    const ph = uploadPlaceholder('shot [1].png', 'tok_1')
    const text = `before\n${ph}\nafter`
    expect(hasPlaceholder(text, 'tok_1')).toBe(true)
    expect(replacePlaceholder(text, 'tok_1', '![shot](/api/attachments/3?inline=1)')).toBe('before\n![shot](/api/attachments/3?inline=1)\nafter')
    expect(replacePlaceholder(text, 'other', 'x')).toBe(text)
    expect(stripPlaceholders(text)).toBe('before\nafter')
  })
})
