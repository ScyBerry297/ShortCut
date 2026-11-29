import { useEffect, useMemo, useRef, useState } from 'react'
import { fmtDuration, fmtMicros, METHOD_INFO, buildNarration, positionOf } from './explain'
import type { Narration } from './explain'
import { isRunning } from './playback'
import type { Animation } from './playback'
import type { Algorithm, LatLon, RouteResponse } from './api'

interface Props {
  algo: Algorithm
  result: RouteResponse | null
  a: LatLon | null
  b: LatLon | null
  anim: Animation
  loading: boolean
}

/** Lines shown at once in the live log; older ones scroll out of view. */
const VISIBLE_LINES = 7

function Metric({ label, value, unit }: { label: string; value: string; unit?: string }) {
  return (
    <div className="metric">
      <dt>{label}</dt>
      <dd>
        {value}
        {unit && <span className="unit">{unit}</span>}
      </dd>
    </div>
  )
}

function splitDuration(s: number): [string, string] {
  const t = fmtDuration(s)
  const m = t.match(/^([\d.]+)\s*(.*)$/)
  return m ? [m[1], ` ${m[2]}`] : [t, '']
}

function Results({ r, loading }: { r: RouteResponse | null; loading: boolean }) {
  if (!r) {
    return (
      <dl className="metrics placeholder" aria-busy={loading}>
        {['Travel time', 'Distance', 'Nodes settled', 'Edges relaxed', 'Query time'].map((l) => (
          <Metric key={l} label={l} value={loading ? '…' : '—'} />
        ))}
      </dl>
    )
  }
  const d = r.debug
  const [qt, qtUnit] = fmtMicros(r.stats.query_micros).split(' ')
  const [tt, ttUnit] = splitDuration(r.duration_seconds)
  return (
    <>
      <dl className="metrics">
        <Metric label="Travel time" value={tt} unit={ttUnit} />
        <Metric label="Distance" value={(r.distance_meters / 1000).toFixed(1)} unit=" km" />
        <Metric label="Nodes settled" value={r.stats.nodes_settled.toLocaleString()} />
        <Metric label="Edges relaxed" value={r.stats.edges_relaxed.toLocaleString()} />
        <Metric label="Query time" value={qt} unit={` ${qtUnit ?? ''}`} />
      </dl>
      {d?.truncated && (
        <p className="note">
          The map shows an even sample of {(d.forward.length + d.backward.length).toLocaleString()} of the{' '}
          {d.total_settled.toLocaleString()} settled nodes.
        </p>
      )}
    </>
  )
}

function Phases({ narration, pos }: { narration: Narration; pos: number }) {
  if (narration.phases.length === 0) return null
  return (
    <ol className="phases" aria-label="Stages of the query">
      {narration.phases.map((p) => {
        const state = pos >= p.end ? 'done' : pos >= p.start ? 'active' : 'todo'
        return (
          <li key={p.id} className={`phase ${state}`}>
            {p.label}
          </li>
        )
      })}
    </ol>
  )
}

export default function PaneInfo({ algo, result, a, b, anim, loading }: Props) {
  const info = METHOD_INFO[algo]
  const narration = useMemo(() => buildNarration(result, a, b), [result, a, b])
  const [now, setNow] = useState(() => performance.now())
  const [tab, setTab] = useState<'live' | 'how'>('live')
  const logRef = useRef<HTMLOListElement>(null)

  // Tick while something is playing so the log follows the animation.
  useEffect(() => {
    if (!narration || !isRunning(anim)) return
    const id = window.setInterval(() => setNow(performance.now()), 100)
    return () => window.clearInterval(id)
  }, [narration, anim])

  const pos = result && narration ? positionOf(anim, result, now) : -1
  const shown = narration ? narration.entries.filter((e) => e.at <= pos) : []
  const visible = shown.slice(-VISIBLE_LINES)

  // Keep the newest line in view.
  useEffect(() => {
    const el = logRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [shown.length])

  const tabId = (t: string) => `${algo}-${t}`
  return (
    <div className="pane-info">
      <Results r={result} loading={loading} />

      <div className="tabs" role="tablist" aria-label={`${info.name} details`}>
        {(
          [
            ['live', 'Live decisions'],
            ['how', 'How it works'],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            role="tab"
            id={tabId(id)}
            aria-selected={tab === id}
            aria-controls={`${tabId(id)}-panel`}
            className={tab === id ? 'tab active' : 'tab'}
            onClick={() => setTab(id)}
          >
            {label}
          </button>
        ))}
      </div>

      {tab === 'live' ? (
        <section role="tabpanel" id={`${tabId('live')}-panel`} aria-labelledby={tabId('live')} className="tabpanel">
          {narration && <Phases narration={narration} pos={pos} />}
          {!narration ? (
            <p className="muted">{loading ? 'Computing…' : 'Pick two points to watch the method work through them.'}</p>
          ) : visible.length === 0 ? (
            <p className="muted">Waiting to start…</p>
          ) : (
            <ol className="log" ref={logRef}>
              {visible.map((e, i) => (
                <li
                  key={`${e.at}-${e.tone}-${shown.length - visible.length + i}`}
                  className={`tone-${e.tone}${i === visible.length - 1 ? ' latest' : ''}`}
                >
                  {e.text}
                </li>
              ))}
            </ol>
          )}
        </section>
      ) : (
        <section role="tabpanel" id={`${tabId('how')}-panel`} aria-labelledby={tabId('how')} className="tabpanel how">
          <p className="idea">{info.idea}</p>
          <ul>
            {info.how.map((line) => (
              <li key={line}>{line}</li>
            ))}
          </ul>
          <p className="cost">
            <strong>Trade-off.</strong> {info.cost}
          </p>
        </section>
      )}
    </div>
  )
}
