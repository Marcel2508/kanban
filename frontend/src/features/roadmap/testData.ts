// Shared test data for the roadmap component tests (today = 30 Nov 2026).

import type { IssueType } from '../../api'
import { issue, project, projectData, version } from '../../test/fixtures'

export const EPIC_TYPE: IssueType = { id: 2, project_id: 1, name: 'Epic', icon: 'epic', color: 'purple', position: 1, is_default: false, is_epic: true }
export const TASK_TYPE: IssueType = { id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: true, is_epic: false }

const epic = (p: Parameters<typeof issue>[0]) => issue({ type_id: 2, ...p })

export const EPICS = [
  epic({ id: 18, key: 'WEB-18', title: 'Checkout & payments', start_date: '2026-11-09', target_date: '2027-01-25', lane_id: 2, child_count: 7, child_done: 4, version_id: 2 }),
  epic({ id: 22, key: 'WEB-22', title: 'Blog migration', target_date: '2027-03-15', child_count: 3 }),
  epic({ id: 24, key: 'WEB-24', title: 'Hero & home page redesign', start_date: '2026-10-12', target_date: '2026-11-20', lane_id: 3, child_count: 5, child_done: 5 }),
  epic({ id: 25, key: 'WEB-25', title: 'Newsletter & CRM' }),
  issue({ id: 30, key: 'WEB-30', title: 'A plain task', type_id: 1 }),
]

export const VERSIONS = [
  version({ id: 1, name: '0.9', release_date: '2026-11-02', released: true }),
  version({ id: 2, name: '1.1', release_date: '2027-01-31' }),
  version({ id: 3, name: 'Someday', release_date: null }),
]

export const roadmapProject = (role: 'owner' | 'member' | 'viewer' = 'member', withEpicType = true) =>
  projectData({ project: project({ role, name: 'Website Relaunch' }), versions: VERSIONS, issue_types: withEpicType ? [TASK_TYPE, EPIC_TYPE] : [TASK_TYPE] })
