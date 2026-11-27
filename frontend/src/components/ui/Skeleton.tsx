// Loading placeholders shaped like the content they stand in for.

export function Skeleton({ w = '100%', h = 12, r = 6 }: { w?: number | string; h?: number; r?: number }) {
  return <span className="skel" style={{ width: w, height: h, borderRadius: r }} />
}

export function BoardSkeleton() {
  return (
    <div className="page page-board" aria-busy>
      <div className="page-head"><div className="stack-sm"><Skeleton w={90} h={10} /><Skeleton w={180} h={20} /></div></div>
      <div className="board">
        {[4, 2, 3, 1].map((n, c) => (
          <section key={c} className="column">
            <div className="column-head"><Skeleton w={100} h={12} /></div>
            <div className="column-body">
              {Array.from({ length: n }).map((_, i) => (
                <div key={i} className="card card-skel"><Skeleton w="85%" h={12} /><Skeleton w="55%" h={12} /><div className="row-gap"><Skeleton w={40} h={10} /><span style={{ flex: 1 }} /><Skeleton w={22} h={22} r={11} /></div></div>
              ))}
            </div>
          </section>
        ))}
      </div>
    </div>
  )
}

export function ListSkeleton() {
  return (
    <div className="page" aria-busy>
      <div className="page-head"><div className="stack-sm"><Skeleton w={90} h={10} /><Skeleton w={160} h={20} /></div></div>
      <div className="bl-section">
        {Array.from({ length: 6 }).map((_, i) => (
          <div key={i} className="bl-row"><Skeleton w={16} h={16} r={4} /><Skeleton w={44} h={10} /><Skeleton w={`${40 + ((i * 17) % 40)}%`} h={12} /></div>
        ))}
      </div>
    </div>
  )
}

/** Body of the issue side panel while it loads. */
export function PanelSkeleton() {
  return (
    <div className="panel-scroll stack">
      <Skeleton w="70%" h={22} />
      <div className="row-gap"><Skeleton w={110} h={28} r={14} /><Skeleton w={90} h={28} r={14} /><Skeleton w={130} h={28} r={14} /></div>
      <Skeleton w="100%" h={110} r={12} />
      <Skeleton w="90%" h={12} /><Skeleton w="60%" h={12} />
    </div>
  )
}
