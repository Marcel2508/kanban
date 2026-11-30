/**
 * Copies text; resolves false when copying is impossible.
 * The async clipboard API only exists in secure contexts (HTTPS, localhost); installs reached
 * over plain HTTP (e.g. http://10.0.0.5:8080) fall back to a hidden textarea + execCommand.
 */
export async function copyText(text: string): Promise<boolean> {
  if (window.isSecureContext && navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // denied (e.g. document not focused): try the fallback
    }
  }
  return legacyCopy(text)
}

function legacyCopy(text: string): boolean {
  const active = document.activeElement as HTMLElement | null
  const ta = document.createElement('textarea')
  ta.value = text
  ta.setAttribute('readonly', '')
  // Off-screen but focusable; 16px keeps iOS from zooming.
  ta.style.cssText = 'position:fixed;top:0;left:-9999px;opacity:0;font-size:16px'
  document.body.appendChild(ta)
  ta.focus()
  ta.select()
  ta.setSelectionRange(0, text.length)
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  ta.remove()
  active?.focus?.()
  return ok
}

/** Selects the text of el, so the user can copy it by hand (last resort). */
export function selectContents(el: Element | null) {
  if (!el) return
  const sel = window.getSelection()
  const range = document.createRange()
  range.selectNodeContents(el)
  sel?.removeAllRanges()
  sel?.addRange(range)
}
