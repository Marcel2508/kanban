// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest'
import { escapeLeavesField, isEditableElement, isTypingEvent } from './keyboard'

function el<K extends keyof HTMLElementTagNameMap>(tag: K, attrs: Record<string, string> = {}) {
  const e = document.createElement(tag)
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v)
  document.body.appendChild(e)
  return e
}

/** Dispatches a keydown on `target` and returns the event. */
function keydown(target: EventTarget, init: KeyboardEventInit = {}) {
  const e = new KeyboardEvent('keydown', { key: 'c', bubbles: true, ...init })
  target.dispatchEvent(e)
  return e
}

afterEach(() => { document.body.innerHTML = '' })

describe('keyboard helpers', () => {
  it('treats text inputs, textareas, selects and ARIA text widgets as editable', () => {
    expect(isEditableElement(el('input'))).toBe(true)
    expect(isEditableElement(el('input', { type: 'search' }))).toBe(true)
    expect(isEditableElement(el('textarea'))).toBe(true)
    expect(isEditableElement(el('select'))).toBe(true)
    expect(isEditableElement(el('div', { role: 'textbox' }))).toBe(true)
    expect(isEditableElement(el('div', { role: 'combobox' }))).toBe(true)
  })
  it('does not treat buttons, checkboxes or plain elements as editable', () => {
    expect(isEditableElement(el('input', { type: 'checkbox' }))).toBe(false)
    expect(isEditableElement(el('button'))).toBe(false)
    expect(isEditableElement(el('div'))).toBe(false)
    expect(isEditableElement(null)).toBe(false)
  })
  it('isTypingEvent: by target, by IME composition', () => {
    expect(isTypingEvent(keydown(el('input')))).toBe(true)
    expect(isTypingEvent(keydown(el('div')))).toBe(false)
    expect(isTypingEvent(keydown(el('div'), { isComposing: true }))).toBe(true)
    expect(isTypingEvent(keydown(el('div'), { keyCode: 229 }))).toBe(true)
  })
  it('isTypingEvent falls back to the focused element for window-level events', () => {
    const input = el('input')
    input.focus()
    expect(isTypingEvent(keydown(window))).toBe(true)
    input.blur()
    expect(isTypingEvent(keydown(window))).toBe(false)
  })
  it('escapeLeavesField blurs the field instead of closing the dialog', () => {
    const input = el('input')
    input.focus()
    expect(escapeLeavesField(keydown(input, { key: 'Escape' }))).toBe(true)
    expect(document.activeElement).toBe(document.body)
    // second Escape: not in a field any more → caller closes the dialog
    expect(escapeLeavesField(keydown(document.body, { key: 'Escape' }))).toBe(false)
    // other keys are never handled
    input.focus()
    expect(escapeLeavesField(keydown(input, { key: 'a' }))).toBe(false)
    expect(document.activeElement).toBe(input)
  })
})
