/** Stored link types (directed source → target; relates is symmetric). */
export type LinkType = 'blocks' | 'duplicates' | 'relates'

/** A link seen from one issue's point of view. */
export type LinkKind = 'blocked_by' | 'blocks' | 'duplicates' | 'duplicated_by' | 'relates'

export const LINK_KINDS: LinkKind[] = ['blocked_by', 'blocks', 'duplicates', 'duplicated_by', 'relates']

export interface IssueLink {
  id: number
  type: LinkType
  source_id: number
  target_id: number
  source_key: string
  target_key: string
  created_at: string
}
