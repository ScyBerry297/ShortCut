import { useCallback, useEffect, useMemo, useState } from 'react'
import MapPane from './MapPane'
import type { Animation, CameraSync } from './MapPane'
import { ALGORITHMS, ALGORITHM_LABELS, ApiError, fetchCompare, fetchInfo } from './api'
import type { Algorithm, CompareResponse, InfoResponse, LatLon, RouteResponse } from './api'

/** Upper bound on frontier points the server sends per algorithm. */
const SETTLED_MAX = 20000

// Speed slider: settled nodes revealed per second, on a log scale.
const RATE_MIN_LOG = Math.log10(500)
const RATE_MAX_LOG = Math.log10(500000)

function formatDuration(s: number): string {
  if (s < 60) return `${s.toFixed(0)} s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m} min ${Math.round(s - m * 60)} s`
  return `${Math.floor(m / 60)} h ${m % 60} min`
}

function formatMicros(us: number): string {
  return us >= 1000 ? `${(us / 1000).toFixed(1)} ms` : `${us} µs`
}

function Stats({ r }: { r: RouteResponse | undefined }) {
  if (!r) return <div className="stats empty">No result yet.</div>
  const d = r.debug
  return (
    <dl className="stats">
      <dt>Nodes settled</dt>
      <dd>{r.stats.nodes_settled.toLocaleString()}</dd>
      <dt>Edges relaxed</dt>
      <dd>{r.stats.edges_relaxed.toLocaleString()}</dd>
      <dt>Query time</dt>
      <dd>{formatMicros(r.stats.query_micros)}</dd>
      <dt>Travel time</dt>
      <dd>{formatDuration(r.duration_seconds)}</dd>
      <dt>Distance</dt>
      <dd>{(r.distance_meters / 1000).toFixed(2)} km</dd>
      {d?.truncated && (
        <p className="note">
          Frontier shows an even sample of {(d.forward.length + d.backward.length).toLocaleString()} points; the true
          count is {d.total_settled.toLocaleString()}.
        </p>
      )}
    </dl>
  )
}

function ratioText(left: RouteResponse | undefined, right: RouteResponse | undefined): string | null {
  if (!left || !right || left.algo === right.algo) return null
  const a = left.stats.nodes_settled
  const b = right.stats.nodes_settled
  if (a === 0 || b === 0) return null
  const [more, less, ratio] = a >= b ? [left, right, a / b] : [right, left, b / a]
  return `${ALGORITHM_LABELS[more.algo]} settled ${ratio >= 10 ? ratio.toFixed(0) : ratio.toFixed(1)}x more nodes than ${ALGORITHM_LABELS[less.algo]}.`
}

export default function App() {
  const [info, setInfo] = useState<InfoResponse | null>(null)
  const [infoError, setInfoError] = useState<string | null>(null)
  const [a, setA] = useState<LatLon | null>(null)
  const [b, setB] = useState<LatLon | null>(null)
  const [algos, setAlgos] = useState<[Algorithm, Algorithm]>(['dijkstra', 'ch'])
  const [data, setData] = useState<CompareResponse | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [rateLog, setRateLog] = useState(Math.log10(20000))
  const [anim, setAnim] = useState<Animation>({ startedAt: null, rate: 20000, skipped: false })
  // A stable mutable registry shared by both panes (never replaced, so it
  // never triggers a re-render).
  const [sync] = useState<CameraSync>(() => ({ maps: new Set(), syncing: false }))

  useEffect(() => {
    const ctl = new AbortController()
    fetchInfo(ctl.signal)
      .then(setInfo)
      .catch((e: unknown) => {
        if (!ctl.signal.aborted) setInfoError(e instanceof Error ? e.message : String(e))
      })
    return () => ctl.abort()
  }, [])

  // Query whenever both points or the algorithm pair change.
  useEffect(() => {
    if (!a || !b) return
    const ctl = new AbortController()
    // Loading state is part of starting the request this effect manages.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setLoading(true)
    setError(null)
    fetchCompare(a, b, algos, SETTLED_MAX, ctl.signal)
      .then((res) => {
        setData(res)
        setAnim((prev) => ({ ...prev, startedAt: performance.now(), skipped: false }))
      })
      .catch((e: unknown) => {
        if (ctl.signal.aborted) return
        setData(null)
        setError(e instanceof ApiError || e instanceof Error ? e.message : String(e))
      })
      .finally(() => {
        if (!ctl.signal.aborted) setLoading(false)
      })
    return () => ctl.abort()
  }, [a, b, algos])

  const onMapClick = useCallback(
    (p: LatLon) => {
      if (!a || b) {
        // First click, or a click after a complete route: start over.
        setA(p)
        setB(null)
        setData(null)
        setError(null)
      } else {
        setB(p)
      }
    },
    [a, b],
  )

  const onMarkerMoved = useCallback((which: 'a' | 'b', p: LatLon) => {
    if (which === 'a') setA(p)
    else setB(p)
  }, [])

  const reset = () => {
    setA(null)
    setB(null)
    setData(null)
    setError(null)
  }

  const setRate = (v: number) => {
    setRateLog(v)
    const rate = Math.round(10 ** v)
    // Keep the revealed fraction continuous when the speed changes mid-play.
    setAnim((prev) => {
      if (prev.startedAt === null) return { ...prev, rate }
      const elapsed = (performance.now() - prev.startedAt) / 1000
      return { ...prev, rate, startedAt: performance.now() - ((elapsed * prev.rate) / rate) * 1000 }
    })
  }

  const left = data?.results[0]
  const right = data?.results[1]
  const ratio = useMemo(() => ratioText(left, right), [left, right])

  const status = infoError
    ? `Server unavailable: ${infoError}`
    : loading
      ? 'Computing routes…'
      : error
        ? error
        : !a
          ? 'Click the map to set the start point (A).'
          : !b
            ? 'Click again to set the end point (B).'
            : (ratio ?? 'Route computed.')

  return (
    <div className="app">
      <header>
        <h1>Shortest paths on a road network</h1>
        {info && (
          <p className="sub">
            {info.nodes.toLocaleString()} nodes · {info.edges.toLocaleString()} edges · {info.shortcuts.toLocaleString()}{' '}
            CH shortcuts
          </p>
        )}
      </header>

      <section className="controls" aria-label="Controls">
        {(['Left map', 'Right map'] as const).map((label, idx) => (
          <label key={label}>
            {label}
            <select
              value={algos[idx]}
              onChange={(e) => {
                const v = e.target.value as Algorithm
                setAlgos((prev) => (idx === 0 ? [v, prev[1]] : [prev[0], v]))
              }}
            >
              {ALGORITHMS.map((alg) => (
                <option key={alg} value={alg}>
                  {ALGORITHM_LABELS[alg]}
                </option>
              ))}
            </select>
          </label>
        ))}
        <label className="speed">
          Speed: {Math.round(10 ** rateLog).toLocaleString()} nodes/s
          <input
            type="range"
            min={RATE_MIN_LOG}
            max={RATE_MAX_LOG}
            step={0.01}
            value={rateLog}
            onChange={(e) => setRate(Number(e.target.value))}
          />
        </label>
        <button
          type="button"
          disabled={!data}
          onClick={() => setAnim((p) => ({ ...p, startedAt: performance.now(), skipped: false }))}
        >
          Replay
        </button>
        <button type="button" disabled={!data} onClick={() => setAnim((p) => ({ ...p, skipped: true }))}>
          Skip to end
        </button>
        <button type="button" onClick={reset} disabled={!a}>
          Reset
        </button>
      </section>

      <p className={`status${error || infoError ? ' error' : ''}`} role="status" aria-live="polite">
        {status}
      </p>

      <main className="panes">
        {([0, 1] as const).map((idx) => {
          const r = idx === 0 ? left : right
          return (
            <div className="pane" key={idx}>
              <MapPane
                title={ALGORITHM_LABELS[algos[idx]]}
                info={info}
                result={r ?? null}
                a={a}
                b={b}
                anim={anim}
                sync={sync}
                onMapClick={onMapClick}
                onMarkerMoved={onMarkerMoved}
              />
              <Stats r={r} />
            </div>
          )
        })}
      </main>

      <footer>
        <span className="legend">
          <i className="dot fw" /> forward search <i className="dot bw" /> backward search <i className="line" /> route
        </span>
        <span>Map data © OpenStreetMap contributors (ODbL)</span>
      </footer>
    </div>
  )
}
