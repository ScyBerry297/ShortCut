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
}

/** Lines shown at once in the live log; older ones scroll out of view. */
const VISIBLE_LINES = 7

function Results({ r }: { r: RouteResponse | null }) {
  if (!r) return <p className="muted">No result yet. Click two points on the map.</p>
  const d = r.debug
  return (
    <>
      <dl className="stats">
        <dt>Nodes settled</dt>
        <dd>{r.stats.nodes_settled.toLocaleString()}</dd>
        <dt>Edges relaxed</dt>
        <dd>{r.stats.edges_relaxed.toLocaleString()}</dd>
        <dt>Query time</dt>
        <dd>{fmtMicros(r.stats.query_micros)}</dd>
        <dt>Travel time</dt>
        <dd>{fmtDuration(r.duration_seconds)}</dd>
        <dt>Distance</dt>
        <dd>{(r.distance_meters / 1000).toFixed(2)} km</dd>
      </dl>
      {d?.truncated && (
        <p className="note">
          Frontier shows an even sample of {(d.forward.length + d.backward.length).toLocaleString()} points; the true
          count is {d.total_settled.toLocaleString()}.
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

export default function PaneInfo({ algo, result, a, b, anim }: Props) {
  const info = METHOD_INFO[algo]
  const narration = useMemo(() => buildNarration(result, a, b), [result, a, b])
  const [now, setNow] = useState(() => performance.now())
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

  return (
    <div className="pane-info">
      <section aria-label={`${info.name} results`}>
        <h3>Results</h3>
        <Results r={result} />
      </section>

      <details open className="how">
        <summary>How {info.name} works</summary>
        <p className="idea">{info.idea}</p>
        <ul>
          {info.how.map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
        <p className="cost">
          <strong>Trade-off:</strong> {info.cost}
        </p>
      </details>

      <section aria-label={`${info.name} live decisions`}>
        <h3>What it is doing for this A → B</h3>
        {narration && <Phases narration={narration} pos={pos} />}
        {!narration ? (
          <p className="muted">Pick two points to watch the method work through them.</p>
        ) : visible.length === 0 ? (
          <p className="muted">Waiting to start…</p>
        ) : (
          <ol className="log" ref={logRef}>
            {visible.map((e, i) => (
              <li key={`${e.at}-${e.tone}-${shown.length - visible.length + i}`} className={`tone-${e.tone}${i === visible.length - 1 ? ' latest' : ''}`}>
                {e.text}
              </li>
            ))}
          </ol>
        )}
      </section>
    </div>
  )
}
