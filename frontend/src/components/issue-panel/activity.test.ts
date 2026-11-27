import { describe, expect, it } from 'vitest'
import { makeT } from '../../i18n'
import { activityText } from './activity'

const t = makeT('en')
const a = (action: string, p: { field?: string; old_value?: string; new_value?: string } = {}) => ({ action, field: '', old_value: '', new_value: '', ...p })

describe('activityText', () => {
  it('describes simple actions', () => {
    expect(activityText(t, a('created'))).toBe('created the issue')
    expect(activityText(t, a('commented'))).toBe('commented')
    expect(activityText(t, a('attached', { new_value: 'shot.png' }))).toBe('attached shot.png')
    expect(activityText(t, a('detached', { old_value: 'shot.png' }))).toBe('removed the attachment shot.png')
  })
  it('describes issues imported from Jira/OpenProject', () => {
    expect(activityText(t, a('imported', { new_value: 'jira ABC-12' }))).toBe('imported the issue (jira ABC-12)')
  })
  it('describes field changes', () => {
    expect(activityText(t, a('updated', { field: 'lane', old_value: 'To do', new_value: 'Done' }))).toBe('changed the status from “To do” to “Done”')
    expect(activityText(t, a('updated', { field: 'priority', old_value: 'low', new_value: 'high' }))).toBe('changed the priority from “Low” to “High”')
    expect(activityText(t, a('updated', { field: 'lane', new_value: 'Done' }))).toBe('set the status to “Done”')
    expect(activityText(t, a('updated', { field: 'lane', old_value: 'Done' }))).toBe('cleared the status (“Done”)')
    // description diffs are not shown inline
    expect(activityText(t, a('updated', { field: 'description', old_value: 'a', new_value: 'b' }))).toBe('changed the description')
  })
  it('delegates link activities and falls back to the raw action', () => {
    expect(activityText(t, a('link_added', { field: 'blocks', new_value: 'WEB-2' }))).toContain('WEB-2')
    expect(activityText(t, a('something_new'))).toBe('something_new')
  })
})
