import { useCallback, useEffect, useMemo, useState } from 'react'
import MapPane from './MapPane'
import type { CameraSync } from './MapPane'
import PaneInfo from './PaneInfo'
import { ALGORITHMS, ALGORITHM_LABELS, ApiError, fetchCompare, fetchHierarchy, fetchInfo } from './api'
import type { Algorithm, CompareResponse, HierarchyResponse, InfoResponse, LatLon, RouteResponse } from './api'
import { initialAnimation, restarted, toggled, withSpeed } from './playback'
import type { Animation } from './playback'

/** Upper bound on frontier points the server sends per algorithm. */
const SETTLED_MAX = 20000

// Speed slider: settled nodes revealed per second, on a log scale.
const RATE_MIN_LOG = Math.log10(500)
const RATE_MAX_LOG = Math.log10(500000)

// Story pace slider for Contraction Hierarchies, as a multiple of normal speed.
const PACE_MIN_LOG = Math.log10(0.25)
const PACE_MAX_LOG = Math.log10(4)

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
  const [paceLog, setPaceLog] = useState(0)
  const [anim, setAnim] = useState<Animation>(initialAnimation)
  const [hierarchy, setHierarchy] = useState<HierarchyResponse | null>(null)
  const [hierOn, setHierOn] = useState(false)
  const [hierReplay, setHierReplay] = useState<number | null>(null)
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

  // Node importance for the hierarchy overlay, fetched once when a Contraction
  // Hierarchies pane is on screen.
  const hasCH = algos.includes('ch')
  useEffect(() => {
    if (!hasCH || hierarchy) return
    const ctl = new AbortController()
    fetchHierarchy(20000, ctl.signal)
      .then(setHierarchy)
      .catch(() => {
        // The overlay is optional; the rest of the app works without it.
      })
    return () => ctl.abort()
  }, [hasCH, hierarchy])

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
        setAnim((prev) => restarted(prev, performance.now()))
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
    setAnim((prev) => withSpeed(prev, 'rate', Math.round(10 ** v), performance.now()))
  }

  const setPace = (v: number) => {
    setPaceLog(v)
    setAnim((prev) => withSpeed(prev, 'pace', 10 ** v, performance.now()))
  }

  const replayContraction = () => {
    setHierOn(true)
    setHierReplay(performance.now())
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
          Frontier speed: {Math.round(10 ** rateLog).toLocaleString()} nodes/s
          <input
            type="range"
            min={RATE_MIN_LOG}
            max={RATE_MAX_LOG}
            step={0.01}
            value={rateLog}
            onChange={(e) => setRate(Number(e.target.value))}
          />
        </label>
        {hasCH && (
          <label className="speed">
            Hierarchy story pace: {(10 ** paceLog).toFixed(2)}x
            <input
              type="range"
              min={PACE_MIN_LOG}
              max={PACE_MAX_LOG}
              step={0.01}
              value={paceLog}
              onChange={(e) => setPace(Number(e.target.value))}
            />
          </label>
        )}
        <button type="button" disabled={!data} onClick={() => setAnim((p) => restarted(p, performance.now()))}>
          Replay
        </button>
        <button
          type="button"
          disabled={!data || anim.skipped}
          onClick={() => setAnim((p) => toggled(p, performance.now()))}
        >
          {anim.pausedAt === null ? 'Pause' : 'Resume'}
        </button>
        <button type="button" disabled={!data} onClick={() => setAnim((p) => ({ ...p, skipped: true }))}>
          Skip to end
        </button>
        <button type="button" onClick={reset} disabled={!a}>
          Reset
        </button>
        {hasCH && (
          <fieldset className="hier-controls">
            <legend>Hierarchy</legend>
            <label className="check">
              <input type="checkbox" checked={hierOn} disabled={!hierarchy} onChange={(e) => setHierOn(e.target.checked)} />
              Show junction importance
            </label>
            <button type="button" disabled={!hierarchy} onClick={replayContraction}>
              Replay contraction order
            </button>
          </fieldset>
        )}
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
                hierarchy={algos[idx] === 'ch' ? hierarchy : null}
                showHierarchy={algos[idx] === 'ch' && hierOn}
                hierReplay={algos[idx] === 'ch' ? hierReplay : null}
                onMapClick={onMapClick}
                onMarkerMoved={onMarkerMoved}
              />
              <PaneInfo algo={algos[idx]} result={r ?? null} a={a} b={b} anim={anim} />
            </div>
          )
        })}
      </main>

      <footer>
        <span className="legend">
          <i className="dot fw" /> forward search <i className="dot bw" /> backward search <i className="line" /> route{' '}
          <i className="line short" /> shortcut <i className="dot big" /> bigger dot = more important junction
        </span>
        <span>Map data © OpenStreetMap contributors (ODbL)</span>
      </footer>
    </div>
  )
}
