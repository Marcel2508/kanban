import type { Lane } from '../../api'
import { laneTone } from '../../lib/lanes'
import { StatusDot } from '../ui'

/** Status pill (dot + lane name), e.g. in backlog rows. */
export function LanePill({ lane, lanes }: { lane?: Lane; lanes: Lane[] }) {
  if (!lane) return null
  return <span className="lane-pill"><StatusDot tone={laneTone(lane, lanes)} />{lane.name}</span>
}
