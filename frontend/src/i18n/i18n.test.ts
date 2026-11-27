import { describe, expect, it } from 'vitest'
import { ApiError } from '../api'
import { errorText, makeT } from '.'

describe('i18n', () => {
  const de = makeT('de')
  const en = makeT('en')

  it('translates and interpolates', () => {
    expect(de('app.save')).toBe('Speichern')
    expect(en('app.save')).toBe('Save')
    expect(en('filter.count', { n: 3, t: 10 })).toBe('3 of 10')
    expect(de('backlog.subtasks', { d: 1, n: 2 })).toBe('1/2 Subtickets')
  })
  it('leaves unknown placeholders untouched', () => {
    expect(en('filter.count', { n: 1 })).toBe('1 of {t}')
  })
  it('errorText maps API error codes', () => {
    expect(errorText(en, new ApiError(401, 'invalid_credentials', 'x'))).toBe('Wrong login or password.')
    expect(errorText(de, new ApiError(502, 'smtp_failed', 'connection refused'))).toBe('Versand fehlgeschlagen: connection refused')
    expect(errorText(en, new ApiError(500, 'weird_code', 'boom'))).toBe('Something went wrong: boom')
    expect(errorText(en, 'plain string')).toBe('Something went wrong: plain string')
  })
})
