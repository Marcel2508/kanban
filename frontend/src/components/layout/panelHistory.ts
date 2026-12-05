// History bookkeeping for the issue panel (?issue=KEY): entries pushed by opening a panel carry
// { panel: depth }, so closing it can go back in history instead of leaving a dead entry
// (otherwise "back" after ✕ appears to do nothing).

/** Number of stacked panel entries on top of the page entry (0 = opened via a deep link). */
export function panelDepth(state: unknown): number {
  const d = (state as { panel?: unknown } | null)?.panel
  return typeof d === 'number' && d > 0 ? d : 0
}

/** History state for an entry that opens (another) panel on top of the current location. */
export const nextPanelState = (state: unknown) => ({ panel: panelDepth(state) + 1, ...(pageChanged(state) && { pageChanged: true }) })

/**
 * State for a change of the page under an open panel (e.g. the roadmap's filters, kept in the URL):
 * closing the panel must not go back past it, so it only removes the panel then.
 */
export const pageChangedState = (state: unknown) => (panelDepth(state) > 0 ? { panel: panelDepth(state), pageChanged: true } : state)

/** Whether the page under the panel changed since the panel opened (see pageChangedState). */
export const pageChanged = (state: unknown) => (state as { pageChanged?: unknown } | null)?.pageChanged === true
