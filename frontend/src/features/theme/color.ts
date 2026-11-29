// Accent color math: derive the accent tokens for light and dark mode from one
// brand color, keeping WCAG contrast for text and buttons.

export type RGB = [number, number, number]

export const DEFAULT_ACCENT = '#5a57d8'

// Surfaces the tokens are used on (must match styles.css).
const LIGHT = { surface: '#ffffff', page: '#f7f7f9' }
const DARK = { surface: '#17181d', page: '#0f1014' }
const INK = '#111318'

export function isHex(s: string): boolean {
  return /^#[0-9a-fA-F]{6}$/.test(s)
}

export function hexToRgb(hex: string): RGB {
  const n = parseInt(hex.slice(1), 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}

export function rgbToHex([r, g, b]: RGB): string {
  return '#' + [r, g, b].map((v) => Math.round(Math.min(255, Math.max(0, v))).toString(16).padStart(2, '0')).join('')
}

/** Mix a toward b by t (0 = a, 1 = b). */
export function mix(a: string, b: string, t: number): string {
  const x = hexToRgb(a), y = hexToRgb(b)
  return rgbToHex([x[0] + (y[0] - x[0]) * t, x[1] + (y[1] - x[1]) * t, x[2] + (y[2] - x[2]) * t])
}

export function luminance(hex: string): number {
  const [r, g, b] = hexToRgb(hex).map((v) => {
    const c = v / 255
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

export function contrast(a: string, b: string): number {
  const la = luminance(a), lb = luminance(b)
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05)
}

/** Move color toward target in small steps until ok() holds (or give up at full target). */
function adjustUntil(color: string, target: string, ok: (c: string) => boolean): string {
  let c = color
  for (let i = 1; i <= 20 && !ok(c); i++) c = mix(color, target, i * 0.05)
  return c
}

/** Text color for content on top of the accent (white unless it lacks contrast). */
export function onColor(bg: string): string {
  if (contrast('#ffffff', bg) >= 4.5) return '#ffffff'
  return contrast(INK, bg) > contrast('#ffffff', bg) ? INK : '#ffffff'
}

export interface AccentTokens {
  accent: string // fills: buttons, switches' track, logo, highlights — the brand color itself where possible
  hover: string
  soft: string
  text: string // accent-colored text (links, badges): >= 4.5:1
  line: string // thin lines, icons, focus rings: >= 3:1 against the page
  on: string // text on the accent fill
}

// A fill only needs to stand apart from the page a little (its label carries the meaning), so the
// brand color is kept unless it nearly vanishes, e.g. near-white in light or near-black in dark mode.
const MIN_FILL_CONTRAST = 1.5

export function lightTokens(base: string): AccentTokens {
  const accent = adjustUntil(base, '#000000', (c) => contrast(c, LIGHT.surface) >= MIN_FILL_CONTRAST)
  const soft = mix(LIGHT.surface, accent, 0.1)
  const line = adjustUntil(base, '#000000', (c) => contrast(c, LIGHT.surface) >= 3 && contrast(c, LIGHT.page) >= 3)
  const text = adjustUntil(base, '#000000', (c) => contrast(c, LIGHT.surface) >= 4.5 && contrast(c, soft) >= 4.5)
  return { accent, hover: mix(accent, '#000000', 0.1), soft, text, line, on: onColor(accent) }
}

export function darkTokens(base: string): AccentTokens {
  const accent = adjustUntil(base, '#ffffff', (c) => contrast(c, DARK.page) >= MIN_FILL_CONTRAST && contrast(c, DARK.surface) >= MIN_FILL_CONTRAST)
  const soft = mix(DARK.surface, accent, 0.2)
  // Brighten dark brand colors so lines and icons stand out on the dark page (>= 3.5:1).
  const line = adjustUntil(base, '#ffffff', (c) => contrast(c, DARK.page) >= 3.5 && contrast(c, DARK.surface) >= 3)
  const text = adjustUntil(mix(line, '#ffffff', 0.3), '#ffffff', (c) => contrast(c, DARK.surface) >= 4.5 && contrast(c, soft) >= 4.5)
  return { accent, hover: mix(accent, '#ffffff', 0.12), soft, text, line, on: onColor(accent) }
}

function block(t: AccentTokens): string {
  return `--accent:${t.accent};--accent-hover:${t.hover};--accent-soft:${t.soft};--accent-text:${t.text};--accent-line:${t.line};--on-accent:${t.on};`
}

/** CSS that overrides the built-in accent tokens for both color schemes. */
export function accentCSS(base: string): string {
  if (!isHex(base)) return ''
  return `:root{${block(lightTokens(base))}}:root[data-theme="dark"]{${block(darkTokens(base))}}`
}

/** Default app icon (three bars) as SVG, colored with the accent. */
export function markSVG(accent: string): string {
  const on = onColor(accent)
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="7" fill="${accent}"/>` +
    `<rect x="7" y="8" width="5" height="16" rx="1.5" fill="${on}"/><rect x="14" y="8" width="5" height="11" rx="1.5" fill="${on}" opacity=".85"/>` +
    `<rect x="21" y="8" width="5" height="7" rx="1.5" fill="${on}" opacity=".7"/></svg>`
}
