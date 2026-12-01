// Keyboard helpers. Global single-key shortcuts must never fire while the user is typing.

export const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)

/** Label of the platform's command modifier. */
export const modKeyLabel = isMac ? '⌘' : 'Ctrl'

/** Input types that do not take text (shortcuts may fire while they are focused). */
const NON_TEXT_INPUTS = ['checkbox', 'radio', 'button', 'submit', 'reset', 'range', 'color', 'file', 'image']

/** True for elements that accept typed text (inputs, textareas, selects, contenteditable, ARIA text widgets). */
export function isEditableElement(el: Element | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  if (el.isContentEditable) return true
  if (el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement) return true
  if (el instanceof HTMLInputElement) return !NON_TEXT_INPUTS.includes(el.type)
  const role = el.getAttribute('role')
  return role === 'textbox' || role === 'combobox' || role === 'searchbox' || role === 'spinbutton'
}

/**
 * True while the user is typing: focus is in an editable element, or an IME composition
 * is in progress. Global keyboard shortcuts must never fire in that state.
 */
export function isTypingEvent(e: KeyboardEvent): boolean {
  // keyCode 229 = "Process" key emitted by IMEs while composing (Safari reports it without isComposing).
  if (e.isComposing || e.keyCode === 229) return true
  const el = (e.target instanceof HTMLElement ? e.target : null) ?? (document.activeElement as HTMLElement | null)
  return isEditableElement(el)
}

/**
 * Escape inside a text field only leaves the field (blur); a second Escape closes the
 * surrounding dialog/panel. Prevents losing typed text by accident. Returns true when handled.
 */
export function escapeLeavesField(e: KeyboardEvent): boolean {
  if (e.key !== 'Escape' || !isTypingEvent(e)) return false
  ;(document.activeElement as HTMLElement | null)?.blur()
  return true
}

/** True while a modal dialog or popup menu is open (they handle keys themselves). */
export const overlayOpen = () => !!document.querySelector('.modal-backdrop, .menu, .datepicker, .viewer, .rm-print')
