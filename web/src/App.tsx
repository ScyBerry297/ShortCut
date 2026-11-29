import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import MapPane from './MapPane'
import type { CameraSync } from './MapPane'
import PaneInfo from './PaneInfo'
import Icon from './Icons'
import { ALGORITHMS, ALGORITHM_LABELS, ApiError, fetchCompare, fetchHierarchy, fetchInfo } from './api'
import type { Algorithm, CompareResponse, HierarchyResponse, InfoResponse, LatLon, RouteResponse } from './api'
import { chTimeline } from './explain'
import { fresh, initialAnimation, isRunning, restarted, skippedToEnd, toggled, withSpeed } from './playback'
import type { Animation } from './playback'
import { initialTheme, saveTheme } from './theme'
import type { Theme } from './theme'

/** Product name and one-line pitch shown in the header. */
const APP_TITLE = 'Shortcut'
const APP_TAGLINE = 'Comparing algorithms for shortest path'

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
  return `${ALGORITHM_LABELS[more.algo]} settled ${ratio >= 10 ? ratio.toFixed(0) : ratio.toFixed(1)}× more nodes than ${ALGORITHM_LABELS[less.algo]}`
}

/** Real seconds until every pane's playback has finished. */
function playbackSeconds(results: RouteResponse[], anim: Animation): number {
  let end = 0
  for (const r of results) {
    const d = r.debug
    if (!d) continue
    if (d.ch) end = Math.max(end, chTimeline(d.ch).total / anim.pace)
    else if (d.total_settled > 0) end = Math.max(end, d.total_settled / anim.rate)
  }
  return end
}

const compact = (n: number) =>
  n >= 1e6 ? `${(n / 1e6).toFixed(n >= 1e7 ? 0 : 1)}M` : n >= 1e4 ? `${Math.round(n / 1e3)}k` : n.toLocaleString()

export default function App() {
  const [theme, setTheme] = useState<Theme>(initialTheme)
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
  // Clock sample taken when playback should have finished (see below).
  const [now, setNow] = useState(() => performance.now())
  // A stable mutable registry shared by both panes (never replaced, so it
  // never triggers a re-render).
  const [sync] = useState<CameraSync>(() => ({ maps: new Set(), syncing: false }))

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    saveTheme(theme)
  }, [theme])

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

  // Query whenever both points or the algorithm pair change. The previous
  // result is cleared immediately, so it can never linger on the maps under
  // the new markers while the new routes are computed.
  useEffect(() => {
    if (!a || !b) return
    const ctl = new AbortController()
    // Clearing old results and starting the load belong to this request.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setData(null)
    setAnim(fresh)
    setLoading(true)
    setError(null)
    fetchCompare(a, b, algos, SETTLED_MAX, ctl.signal)
      .then((res) => {
        setData(res)
        setAnim((prev) => restarted(prev, performance.now()))
      })
      .catch((e: unknown) => {
        if (ctl.signal.aborted) return
        setError(e instanceof ApiError || e instanceof Error ? e.message : String(e))
      })
      .finally(() => {
        if (!ctl.signal.aborted) setLoading(false)
      })
    return () => ctl.abort()
  }, [a, b, algos])

  // When playback is due to finish, sample the clock once so the transport
  // controls switch to their "finished" state without a per-frame re-render.
  const endSec = useMemo(() => (data ? playbackSeconds(data.results, anim) : 0), [data, anim])
  useEffect(() => {
    if (!data || !isRunning(anim) || anim.startedAt === null) return
    const remaining = anim.startedAt + endSec * 1000 - performance.now()
    const id = window.setTimeout(() => setNow(performance.now()), Math.max(0, remaining) + 50)
    return () => window.clearTimeout(id)
  }, [data, anim, endSec])

  const endsAt = anim.startedAt === null ? Infinity : anim.startedAt + endSec * 1000
  const ended = !!data && (anim.skipped || (anim.pausedAt ?? now) >= endsAt)
  const paused = !!data && !ended && anim.pausedAt !== null

  const onMapClick = useCallback(
    (p: LatLon) => {
      if (!a || b) {
        // First click, or a click after a complete route: start over.
        setA(p)
        setB(null)
        setData(null)
        setError(null)
        setAnim(fresh)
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

  const replay = useCallback(() => setAnim((p) => restarted(p, performance.now())), [])
  const togglePause = useCallback(() => setAnim((p) => toggled(p, performance.now())), [])
  const skip = useCallback(() => setAnim(skippedToEnd), [])
  // Reset clears everything drawn on the maps, including the hierarchy
  // overlay and a running contraction replay.
  const reset = useCallback(() => {
    setA(null)
    setB(null)
    setData(null)
    setError(null)
    setLoading(false)
    setAnim(fresh)
    setHierOn(false)
    setHierReplay(null)
  }, [])

  // Keyboard: Space pause/resume (or replay when finished), R replay, Esc reset.
  const keys = useRef({ data, ended, replay, togglePause, reset })
  useEffect(() => {
    keys.current = { data, ended, replay, togglePause, reset }
  })
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null
      if (e.ctrlKey || e.metaKey || e.altKey || (t && t.closest('input, select, textarea, button'))) return
      const k = keys.current
      if (e.key === 'Escape') k.reset()
      else if (!k.data) return
      else if (e.key === ' ') {
        e.preventDefault()
        if (k.ended) k.replay()
        else k.togglePause()
      } else if (e.key === 'r' || e.key === 'R') k.replay()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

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

  const step = !a ? 0 : !b ? 1 : 2
  const steps = ['Click a start point', 'Click an end point', 'Watch the searches']
  const message = infoError
    ? `Server unavailable: ${infoError}`
    : error
      ? error
      : loading
        ? 'Computing routes…'
        : ended && ratio
          ? ratio
          : ''

  return (
    <div className="app">
      <header className="topbar">
        <div className="brand">
          <h1>{APP_TITLE}</h1>
          <p className="tagline">{APP_TAGLINE}</p>
        </div>
        <div className="top-right">
          {info && (
            <ul className="chips" aria-label="Road network">
              <li>
                <strong>{compact(info.nodes)}</strong> junctions
              </li>
              <li>
                <strong>{compact(info.edges)}</strong> road segments
              </li>
              <li>
                <strong>{compact(info.shortcuts)}</strong> shortcuts
              </li>
            </ul>
          )}
          <button
            type="button"
            className="btn ghost icon-only theme-toggle"
            onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
            aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
            title={theme === 'dark' ? 'Light theme' : 'Dark theme'}
          >
            <Icon name={theme === 'dark' ? 'sun' : 'moon'} />
          </button>
        </div>
      </header>

      <section className="toolbar" aria-label="Controls">
        <div className="group compare">
          <label>
            <span className="label">Left</span>
            <select
              value={algos[0]}
              onChange={(e) => setAlgos((prev) => [e.target.value as Algorithm, prev[1]])}
            >
              {ALGORITHMS.map((alg) => (
                <option key={alg} value={alg}>
                  {ALGORITHM_LABELS[alg]}
                </option>
              ))}
            </select>
          </label>
          <span className="vs" aria-hidden="true">
            vs
          </span>
          <label>
            <span className="label">Right</span>
            <select
              value={algos[1]}
              onChange={(e) => setAlgos((prev) => [prev[0], e.target.value as Algorithm])}
            >
              {ALGORITHMS.map((alg) => (
                <option key={alg} value={alg}>
                  {ALGORITHM_LABELS[alg]}
                </option>
              ))}
            </select>
          </label>
        </div>

        <div className="group transport" role="group" aria-label="Playback">
          <button
            type="button"
            className="btn primary"
            disabled={!data}
            onClick={ended ? replay : togglePause}
            title={ended ? 'Play again (Space)' : 'Pause or resume (Space)'}
          >
            <Icon name={ended ? 'replay' : paused ? 'play' : 'pause'} /> {ended ? 'Replay' : paused ? 'Resume' : 'Pause'}
          </button>
          <button type="button" className="btn" disabled={!data || ended} onClick={replay} title="Start again from the beginning (R)">
            <Icon name="replay" /> Restart
          </button>
          <button type="button" className="btn" disabled={!data || ended} onClick={skip} title="Show the final state">
            <Icon name="skip" /> Skip to end
          </button>
        </div>

        <div className="group sliders">
          <label className="slider">
            <span className="label">
              Speed <output>{compact(Math.round(10 ** rateLog))} nodes/s</output>
            </span>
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
            <label className="slider">
              <span className="label">
                CH story pace <output>{(10 ** paceLog).toFixed(2)}×</output>
              </span>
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
        </div>

        <button type="button" className="btn ghost" onClick={reset} disabled={!a && !hierOn} title="Clear points and results (Esc)">
          <Icon name="clear" /> Clear
        </button>
      </section>

      {hasCH && (
        <section className="subbar" aria-label="Hierarchy overlay">
          <span className="label">Hierarchy</span>
          <label className="check">
            <input type="checkbox" checked={hierOn} disabled={!hierarchy} onChange={(e) => setHierOn(e.target.checked)} />
            Show junction importance
          </label>
          <button type="button" className="btn small" disabled={!hierarchy} onClick={replayContraction}>
            Replay contraction order
          </button>
          {!hierarchy && <span className="muted">loading…</span>}
        </section>
      )}

      <div className="statusbar">
        <ol className="steps" aria-label="How to use">
          {steps.map((s, i) => (
            <li key={s} className={i < step || (i === 2 && ended) ? 'done' : i === step ? 'current' : ''}>
              <span className="n">{i + 1}</span>
              {s}
            </li>
          ))}
        </ol>
        <p className={`message${error || infoError ? ' error' : ''}`} role="status" aria-live="polite">
          {message}
        </p>
      </div>

      <main className="panes">
        {([0, 1] as const).map((idx) => {
          const r = idx === 0 ? left : right
          return (
            <article className="pane" key={idx}>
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
                theme={theme}
                onMapClick={onMapClick}
                onMarkerMoved={onMarkerMoved}
              />
              <PaneInfo algo={algos[idx]} result={r ?? null} a={a} b={b} anim={anim} loading={loading} />
            </article>
          )
        })}
      </main>

      <footer className="footer">
        <span>
          Keys: <kbd>Space</kbd> pause · <kbd>R</kbd> replay · <kbd>Esc</kbd> clear
        </span>
        <span>Map data © OpenStreetMap contributors (ODbL)</span>
      </footer>
    </div>
  )
}
