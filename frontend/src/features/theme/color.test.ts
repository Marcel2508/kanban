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

  it('keeps the brand color for fills in both modes and only adapts lines and text', () => {
    for (const c of ['#facc15', '#ff6600', '#22c55e', '#06b6d4', '#5a57d8', '#1e3a8a']) {
      expect(lightTokens(c).accent).toBe(c)
      expect(darkTokens(c).accent).toBe(c)
    }
    const y = lightTokens('#facc15')
    expect(y.on).not.toBe('#ffffff') // dark label on yellow
    expect(contrast(y.line, '#ffffff')).toBeGreaterThanOrEqual(3) // yellow lines become ochre
    expect(darkTokens('#1e3a8a').line).not.toBe('#1e3a8a') // navy lines are brightened in dark mode
  })

  it('moves near-white and near-black fills just enough to stay visible', () => {
    expect(contrast(lightTokens('#ffffff').accent, '#ffffff')).toBeGreaterThanOrEqual(1.5)
    expect(contrast(darkTokens('#000000').accent, '#17181d')).toBeGreaterThanOrEqual(1.5)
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
      expect(contrast(l.accent, '#ffffff')).toBeGreaterThanOrEqual(1.5)
      expect(contrast(l.line, '#ffffff')).toBeGreaterThanOrEqual(3)
      expect(contrast(l.line, '#f7f7f9')).toBeGreaterThanOrEqual(3)
      expect(contrast(l.text, '#ffffff')).toBeGreaterThanOrEqual(4.5)
      expect(contrast(l.text, l.soft)).toBeGreaterThanOrEqual(4.5)
      expect(contrast(l.on, l.accent)).toBeGreaterThanOrEqual(4.5)

      const d = darkTokens(c)
      expect(contrast(d.accent, '#17181d')).toBeGreaterThanOrEqual(1.5)
      expect(contrast(d.line, '#0f1014')).toBeGreaterThanOrEqual(3.5)
      expect(contrast(d.text, '#17181d')).toBeGreaterThanOrEqual(4.5)
      expect(contrast(d.text, d.soft)).toBeGreaterThanOrEqual(4.5)
      expect(contrast(d.on, d.accent)).toBeGreaterThanOrEqual(4.5)
    })
  }

  it('emits css for both schemes and nothing for invalid input', () => {
    const css = accentCSS(DEFAULT_ACCENT)
    expect(css).toContain('--accent:')
    expect(css).toContain('--accent-line:')
    expect(css).toContain(':root[data-theme="dark"]')
    expect(accentCSS('red')).toBe('')
    expect(accentCSS('#12345')).toBe('')
  })
})
