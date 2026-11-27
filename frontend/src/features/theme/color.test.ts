import { describe, expect, it } from 'vitest'
import { accentCSS, contrast, darkTokens, DEFAULT_ACCENT, hexToRgb, isHex, lightTokens, mix, onColor, rgbToHex } from './color'

const presets = ['#5a57d8', '#2563eb', '#0d9488', '#16a34a', '#ea580c', '#dc2626', '#db2777', '#7c3aed', '#475569', '#facc15', '#a3e635', '#000000', '#ffffff']

describe('color helpers', () => {
  it('converts hex and mixes', () => {
    expect(hexToRgb('#ff8000')).toEqual([255, 128, 0])
    expect(rgbToHex([255, 128, 0])).toBe('#ff8000')
    expect(mix('#000000', '#ffffff', 0.5)).toBe('#808080')
    expect(isHex('#abc')).toBe(false)
    expect(isHex('#a1B2c3')).toBe(true)
  })

  it('computes WCAG contrast', () => {
    expect(contrast('#000000', '#ffffff')).toBeCloseTo(21, 0)
    expect(contrast('#777777', '#777777')).toBeCloseTo(1, 5)
  })

  it('keeps white button text for mid-tones by darkening slightly', () => {
    expect(lightTokens('#0d9488').on).toBe('#ffffff')
    expect(contrast(lightTokens('#facc15').accent, '#ffffff')).toBeGreaterThanOrEqual(4.5) // yellow becomes ochre
  })

  it('picks readable text on the accent', () => {
    expect(onColor('#1d4ed8')).toBe('#ffffff')
    expect(onColor('#facc15')).not.toBe('#ffffff') // yellow needs dark text
  })
})

describe('accent tokens keep contrast for any brand color', () => {
  for (const c of presets) {
    it(c, () => {
      const l = lightTokens(c)
      expect(contrast(l.accent, '#ffffff')).toBeGreaterThanOrEqual(3)
      expect(contrast(l.text, '#ffffff')).toBeGreaterThanOrEqual(4.5)
      expect(contrast(l.text, l.soft)).toBeGreaterThanOrEqual(4.5)
      expect(contrast(l.on, l.accent)).toBeGreaterThanOrEqual(4.5)

      const d = darkTokens(c)
      expect(contrast(d.accent, '#0f1014')).toBeGreaterThanOrEqual(3.5)
      expect(contrast(d.text, '#17181d')).toBeGreaterThanOrEqual(4.5)
      expect(contrast(d.text, d.soft)).toBeGreaterThanOrEqual(4.5)
      expect(contrast(d.on, d.accent)).toBeGreaterThanOrEqual(4.5)
    })
  }

  it('emits css for both schemes and nothing for invalid input', () => {
    const css = accentCSS(DEFAULT_ACCENT)
    expect(css).toContain('--accent:')
    expect(css).toContain('prefers-color-scheme: dark')
    expect(accentCSS('red')).toBe('')
    expect(accentCSS('#12345')).toBe('')
  })
})
