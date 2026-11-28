// History bookkeeping for the issue panel (?issue=KEY): entries pushed by opening a panel carry
// { panel: depth }, so closing it can go back in history instead of leaving a dead entry
// (otherwise "back" after ✕ appears to do nothing).

/** Number of stacked panel entries on top of the page entry (0 = opened via a deep link). */
export function panelDepth(state: unknown): number {
  const d = (state as { panel?: unknown } | null)?.panel
  return typeof d === 'number' && d > 0 ? d : 0
}

/** History state for an entry that opens (another) panel on top of the current location. */
export const nextPanelState = (state: unknown) => ({ panel: panelDepth(state) + 1 })
