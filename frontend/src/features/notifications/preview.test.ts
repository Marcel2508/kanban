import { describe, expect, it } from 'vitest'
import { markdownPreview } from './preview'

describe('markdownPreview', () => {
  it('removes markdown syntax', () => {
    expect(markdownPreview('Sieht **gut** aus! Noch offen:\n\n- [x] Farben\n- [ ] Button-Text kürzen'))
      .toBe('Sieht gut aus! Noch offen:  ☑ Farben  ☐ Button-Text kürzen')
    expect(markdownPreview('Bild: ![hero.png](/api/attachments/3?inline=1) und [Doku](https://x.de)')).toBe('Bild: 🖼 hero.png und Doku')
    expect(markdownPreview('`TODO: return_url` prüfen, _bitte_')).toBe('TODO: return_url prüfen, bitte')
    expect(markdownPreview('# Titel\n> Zitat\n```\ncode\n```\nEnde')).toBe('Titel  Zitat  …  Ende')
  })
  it('keeps snake_case and truncates', () => {
    expect(markdownPreview('see return_url_here')).toBe('see return_url_here')
    expect(markdownPreview('x'.repeat(300), 20)).toHaveLength(20)
  })
})
