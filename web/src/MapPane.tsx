import { useEffect, useRef } from 'react'
import { AttributionControl, GeoJSONSource, Map as MapLibreMap, Marker, NavigationControl } from 'maplibre-gl'
import type { ExpressionSpecification, FilterSpecification, StyleSpecification } from 'maplibre-gl'
import type { Feature, FeatureCollection } from 'geojson'
import type { CHTrace, HierarchyResponse, InfoResponse, LatLon, RouteResponse } from './api'
import { chFrame, chPhaseLabel, chTimeline } from './explain'
import { elapsedSec, isRunning } from './playback'
import type { Animation } from './playback'

/** Lets panes keep their cameras in sync. */
export interface CameraSync {
  maps: Set<MapLibreMap>
  syncing: boolean
}

interface Props {
  title: string
  info: InfoResponse | null
  result: RouteResponse | null
  a: LatLon | null
  b: LatLon | null
  anim: Animation
  sync: CameraSync
  /** Node importance data for the hierarchy overlay (CH panes only). */
  hierarchy: HierarchyResponse | null
  showHierarchy: boolean
  /** performance.now() when the contraction replay started, or null. */
  hierReplay: number | null
  onMapClick: (p: LatLon) => void
  onMarkerMoved: (which: 'a' | 'b', p: LatLon) => void
}

// Blank by default (no external tiles). Set VITE_MAP_STYLE in web/.env.local
// to a MapLibre style URL to get a street basemap.
const BLANK_STYLE: StyleSpecification = {
  version: 8,
  sources: {},
  layers: [{ id: 'background', type: 'background', paint: { 'background-color': '#0e1116' } }],
}
const STYLE: string | StyleSpecification = import.meta.env.VITE_MAP_STYLE || BLANK_STYLE

const EMPTY: FeatureCollection = { type: 'FeatureCollection', features: [] }

function frontierGeoJSON(r: RouteResponse | null): FeatureCollection {
  const d = r?.debug
  if (!d) return EMPTY
  const features: Feature[] = []
  // Each point carries its index i within its direction's settle order, its
  // direction d (0 forward, 1 backward) and, for CH, its importance rank.
  // Playback only changes a layer filter on i, never the source data.
  const ch = d.ch
  if (ch) {
    ch.forward.forEach((p, i) =>
      features.push({ type: 'Feature', properties: { i, d: 0, rank: p.rank }, geometry: { type: 'Point', coordinates: [p.lon, p.lat] } }),
    )
    ch.backward.forEach((p, i) =>
      features.push({ type: 'Feature', properties: { i, d: 1, rank: p.rank }, geometry: { type: 'Point', coordinates: [p.lon, p.lat] } }),
    )
    return { type: 'FeatureCollection', features }
  }
  d.forward.forEach(([lat, lon], i) =>
    features.push({ type: 'Feature', properties: { i, d: 0, rank: 0 }, geometry: { type: 'Point', coordinates: [lon, lat] } }),
  )
  d.backward.forEach(([lat, lon], i) =>
    features.push({ type: 'Feature', properties: { i, d: 1, rank: 0 }, geometry: { type: 'Point', coordinates: [lon, lat] } }),
  )
  return { type: 'FeatureCollection', features }
}

/** CH search trees: one line from each node to the node it was reached from.
 * Shortcut edges (sc = 1) jump over many roads, so they are drawn as long
 * straight lines; ordinary road segments (sc = 0) are short. */
function treeGeoJSON(ch: CHTrace | undefined): FeatureCollection {
  if (!ch) return EMPTY
  const features: Feature[] = []
  const add = (list: CHTrace['forward'], d: 0 | 1) =>
    list.forEach((p, i) => {
      if (p.parent < 0) return
      const q = list[p.parent]
      features.push({
        type: 'Feature',
        properties: { i, d, sc: p.shortcut ? 1 : 0 },
        geometry: { type: 'LineString', coordinates: [[q.lon, q.lat], [p.lon, p.lat]] },
      })
    })
  add(ch.forward, 0)
  add(ch.backward, 1)
  return { type: 'FeatureCollection', features }
}

const pointKey = (p: LatLon) => `${p[0]},${p[1]}`

/** One unpacking stage as a line plus its junctions. Junctions that did not
 * exist in the previous stage (n = 1) are the ones just revealed by unpacking. */
function stageGeoJSON(ch: CHTrace, idx: number): { line: FeatureCollection; pts: FeatureCollection } {
  const stage = ch.stages[idx]
  if (!stage) return { line: EMPTY, pts: EMPTY }
  const prev = idx > 0 ? new Set(ch.stages[idx - 1].map(pointKey)) : null
  const line: FeatureCollection = {
    type: 'FeatureCollection',
    features: [
      { type: 'Feature', properties: {}, geometry: { type: 'LineString', coordinates: stage.map(([lat, lon]) => [lon, lat]) } },
    ],
  }
  const pts: FeatureCollection = {
    type: 'FeatureCollection',
    features: stage.map((p) => ({
      type: 'Feature',
      properties: { n: prev && !prev.has(pointKey(p)) ? 1 : 0, s: idx === 0 ? 1 : 0 },
      geometry: { type: 'Point', coordinates: [p[1], p[0]] },
    })),
  }
  return { line, pts }
}

function meetGeoJSON(ch: CHTrace | undefined): FeatureCollection {
  if (!ch) return EMPTY
  return {
    type: 'FeatureCollection',
    features: [{ type: 'Feature', properties: {}, geometry: { type: 'Point', coordinates: [ch.meet.lon, ch.meet.lat] } }],
  }
}

function hierarchyGeoJSON(h: HierarchyResponse | null): FeatureCollection {
  if (!h) return EMPTY
  return {
    type: 'FeatureCollection',
    features: h.nodes.map(([lat, lon, rank]) => ({
      type: 'Feature',
      properties: { rank },
      geometry: { type: 'Point', coordinates: [lon, lat] },
    })),
  }
}

function routeGeoJSON(r: RouteResponse | null): FeatureCollection {
  if (!r || r.path.length < 2) return EMPTY
  return {
    type: 'FeatureCollection',
    features: [
      {
        type: 'Feature',
        properties: {},
        geometry: { type: 'LineString', coordinates: r.path.map(([lat, lon]) => [lon, lat]) },
      },
    ],
  }
}

/** Dashed connectors from each clicked point to the road node it snapped to. */
function snapGeoJSON(r: RouteResponse | null, a: LatLon | null, b: LatLon | null): FeatureCollection {
  if (!r || !a || !b) return EMPTY
  const line = (p: LatLon, q: { lat: number; lon: number }): Feature => ({
    type: 'Feature',
    properties: {},
    geometry: { type: 'LineString', coordinates: [[p[1], p[0]], [q.lon, q.lat]] },
  })
  return { type: 'FeatureCollection', features: [line(a, r.snapped.from), line(b, r.snapped.to)] }
}

/** Circle radius by zoom; sparse frontiers (CH settles a few hundred nodes)
 * get bigger dots so they stay visible next to a dense Dijkstra frontier. */
function radiusFor(points: number): ExpressionSpecification {
  const k = points < 2000 ? 2.2 : 1
  return ['interpolate', ['linear'], ['zoom'], 8, 1 * k, 14, 2.5 * k, 17, 4 * k]
}

/** CH dots grow with importance: a top-1% junction is drawn much larger than a
 * side street, so the climb toward the main roads is visible. */
const RANK_RADIUS = [
  'interpolate',
  ['linear'],
  ['zoom'],
  8,
  ['*', 0.7, ['+', 2.2, ['*', 8, ['get', 'rank']]]],
  14,
  ['+', 2.2, ['*', 8, ['get', 'rank']]],
  17,
  ['*', 1.5, ['+', 2.2, ['*', 8, ['get', 'rank']]]],
] as ExpressionSpecification

function bboxGeoJSON(info: InfoResponse | null): FeatureCollection {
  if (!info) return EMPTY
  const [s, w, n, e] = info.bbox
  return {
    type: 'FeatureCollection',
    features: [
      {
        type: 'Feature',
        properties: {},
        geometry: { type: 'LineString', coordinates: [[w, s], [e, s], [e, n], [w, n], [w, s]] },
      },
    ],
  }
}

const filterFor = (dir: 0 | 1, n: number): FilterSpecification => [
  'all',
  ['==', ['get', 'd'], dir],
  ['<', ['get', 'i'], n],
]

/** Tree lines revealed so far: the first nf forward and nb backward ones. */
const treeFilter = (nf: number, nb: number, shortcut: 0 | 1): FilterSpecification => [
  'all',
  ['==', ['get', 'sc'], shortcut],
  [
    'any',
    ['all', ['==', ['get', 'd'], 0], ['<', ['get', 'i'], nf]],
    ['all', ['==', ['get', 'd'], 1], ['<', ['get', 'i'], nb]],
  ],
]

const REPLAY_MS = 7000

function setData(map: MapLibreMap, id: string, data: FeatureCollection) {
  const src = map.getSource(id)
  if (src instanceof GeoJSONSource) void src.setData(data)
}

type MapRefs = {
  map: { current: MapLibreMap | null }
  loaded: { current: boolean }
  pending: { current: Array<(m: MapLibreMap) => void> }
}

/** Runs fn now if the map's style has loaded, otherwise right after it does. */
function whenReady(refs: MapRefs, fn: (map: MapLibreMap) => void) {
  const map = refs.map.current
  if (!map) return
  if (refs.loaded.current) fn(map)
  else refs.pending.current.push(fn)
}

function makeMarker(label: string, cls: string): HTMLDivElement {
  const el = document.createElement('div')
  el.className = `marker ${cls}`
  el.textContent = label
  el.setAttribute('aria-label', label === 'A' ? 'Start point' : 'End point')
  return el
}

export default function MapPane({
  title,
  info,
  result,
  a,
  b,
  anim,
  sync,
  hierarchy,
  showHierarchy,
  hierReplay,
  onMapClick,
  onMarkerMoved,
}: Props) {
  const containerRef = useRef<HTMLDivElement>(null)
  const mapRef = useRef<MapLibreMap | null>(null)
  const loadedRef = useRef(false)
  const pendingRef = useRef<Array<(m: MapLibreMap) => void>>([])
  const markersRef = useRef<{ a: Marker | null; b: Marker | null }>({ a: null, b: null })
  const progressRef = useRef<HTMLSpanElement>(null)
  // Latest callbacks, so map event handlers registered once stay current.
  const cbRef = useRef({ onMapClick, onMarkerMoved })
  useEffect(() => {
    cbRef.current = { onMapClick, onMarkerMoved }
  })

  // Create the map once.
  useEffect(() => {
    const container = containerRef.current
    if (!container) return
    const map = new MapLibreMap({ container, style: STYLE, center: [0, 0], zoom: 1, attributionControl: false })
    map.addControl(new NavigationControl({ showCompass: false }), 'top-right')
    map.addControl(new AttributionControl({ compact: true }), 'bottom-right')
    mapRef.current = map
    sync.maps.add(map)

    map.on('load', () => {
      for (const id of ['bbox', 'hier', 'frontier', 'tree', 'route', 'snap', 'stage', 'stagepts', 'meet']) {
        map.addSource(id, { type: 'geojson', data: EMPTY })
      }
      map.addLayer({
        id: 'bbox',
        type: 'line',
        source: 'bbox',
        paint: { 'line-color': '#3a4150', 'line-width': 1, 'line-dasharray': [2, 2] },
      })
      // Node importance (hierarchy overlay): dim for side streets, bright for
      // the junctions that contract last.
      map.addLayer({
        id: 'hier',
        type: 'circle',
        source: 'hier',
        layout: { visibility: 'none' },
        paint: {
          'circle-radius': ['interpolate', ['linear'], ['zoom'], 8, 1.1, 14, 2.2, 17, 3.4],
          'circle-opacity': 0.9,
          'circle-color': ['interpolate', ['linear'], ['get', 'rank'], 0, '#35507f', 0.5, '#4f7fc4', 0.9, '#9db4e8', 0.99, '#ffd166', 1, '#ffffff'],
        },
      })
      // CH search trees: shortcuts are long straight jumps, roads are short.
      for (const [id, sc, width, opacity] of [
        ['tree-road', 0, 1.5, 0.55],
        ['tree-short', 1, 2.6, 0.95],
      ] as const) {
        map.addLayer({
          id,
          type: 'line',
          source: 'tree',
          filter: treeFilter(0, 0, sc),
          layout: { 'line-cap': 'round' },
          paint: {
            'line-color': ['match', ['get', 'd'], 0, '#4ea1ff', '#ff8a3d'],
            'line-width': width,
            'line-opacity': opacity,
          },
        })
      }
      for (const [dir, color] of [
        [0, '#4ea1ff'],
        [1, '#ff8a3d'],
      ] as const) {
        map.addLayer({
          id: `frontier-${dir}`,
          type: 'circle',
          source: 'frontier',
          filter: filterFor(dir, 0),
          paint: {
            'circle-color': color,
            'circle-opacity': 0.75,
            'circle-radius': radiusFor(Infinity),
          },
        })
      }
      map.addLayer({
        id: 'snap',
        type: 'line',
        source: 'snap',
        paint: { 'line-color': '#c9d1d9', 'line-width': 1.5, 'line-dasharray': [1, 2] },
      })
      // The route as the hierarchy sees it, then progressively unpacked.
      map.addLayer({
        id: 'stage-line',
        type: 'line',
        source: 'stage',
        layout: { 'line-join': 'round', 'line-cap': 'round', visibility: 'none' },
        paint: { 'line-color': '#ffd166', 'line-width': 3, 'line-opacity': 0.95 },
      })
      map.addLayer({
        id: 'stage-pts',
        type: 'circle',
        source: 'stagepts',
        layout: { visibility: 'none' },
        paint: {
          'circle-radius': ['case', ['==', ['get', 's'], 1], 5.5, ['==', ['get', 'n'], 1], 3.2, 2.2],
          'circle-color': ['case', ['==', ['get', 'n'], 1], '#ffffff', '#ffd166'],
          'circle-stroke-color': '#0e1116',
          'circle-stroke-width': 1,
        },
      })
      map.addLayer({
        id: 'meet-halo',
        type: 'circle',
        source: 'meet',
        layout: { visibility: 'none' },
        paint: { 'circle-radius': 0, 'circle-color': '#ffffff', 'circle-opacity': 0, 'circle-stroke-color': '#ffffff', 'circle-stroke-width': 2, 'circle-stroke-opacity': 0.8 },
      })
      map.addLayer({
        id: 'meet-dot',
        type: 'circle',
        source: 'meet',
        layout: { visibility: 'none' },
        paint: { 'circle-radius': 7, 'circle-color': '#ffffff', 'circle-stroke-color': '#0e1116', 'circle-stroke-width': 2 },
      })
      map.addLayer({
        id: 'route-casing',
        type: 'line',
        source: 'route',
        layout: { 'line-join': 'round', 'line-cap': 'round' },
        paint: { 'line-color': '#0e1116', 'line-width': 7 },
      })
      map.addLayer({
        id: 'route',
        type: 'line',
        source: 'route',
        layout: { 'line-join': 'round', 'line-cap': 'round' },
        paint: { 'line-color': '#3ddc84', 'line-width': 4 },
      })
      loadedRef.current = true
      for (const fn of pendingRef.current.splice(0)) fn(map)
    })

    map.on('click', (e) => cbRef.current.onMapClick([e.lngLat.lat, e.lngLat.lng]))

    // Camera sync: mirror this map's camera onto the others. The flag stops
    // the mirrored moves from echoing back.
    map.on('move', () => {
      if (sync.syncing) return
      sync.syncing = true
      const cam = { center: map.getCenter(), zoom: map.getZoom(), bearing: map.getBearing(), pitch: map.getPitch() }
      for (const other of sync.maps) if (other !== map) other.jumpTo(cam)
      sync.syncing = false
    })

    return () => {
      sync.maps.delete(map)
      map.remove()
      mapRef.current = null
      loadedRef.current = false
      pendingRef.current = []
    }
  }, [sync])

  // Fit to the network's bounding box when info arrives.
  useEffect(() => {
    if (!info) return
    whenReady({ map: mapRef, loaded: loadedRef, pending: pendingRef }, (map) => {
      setData(map, 'bbox', bboxGeoJSON(info))
      const [s, w, n, e] = info.bbox
      map.fitBounds([[w, s], [e, n]], { padding: 20, animate: false })
    })
  }, [info])

  // Markers.
  useEffect(() => {
    const map = mapRef.current
    if (!map) return
    for (const which of ['a', 'b'] as const) {
      const p = which === 'a' ? a : b
      let m = markersRef.current[which]
      if (!p) {
        m?.remove()
        markersRef.current[which] = null
        continue
      }
      if (!m) {
        m = new Marker({ element: makeMarker(which.toUpperCase(), which), draggable: true })
        m.on('dragend', () => {
          const ll = m!.getLngLat()
          cbRef.current.onMarkerMoved(which, [ll.lat, ll.lng])
        })
        markersRef.current[which] = m
      }
      m.setLngLat([p[1], p[0]]).addTo(map)
    }
  }, [a, b])

  // Route, frontier and CH story data (replaced whenever the result changes).
  useEffect(() => {
    whenReady({ map: mapRef, loaded: loadedRef, pending: pendingRef }, (map) => {
      const ch = result?.debug?.ch
      setData(map, 'frontier', frontierGeoJSON(result))
      setData(map, 'tree', treeGeoJSON(ch))
      setData(map, 'route', routeGeoJSON(result))
      setData(map, 'meet', meetGeoJSON(ch))
      setData(map, 'stage', EMPTY)
      setData(map, 'stagepts', EMPTY)
      const n = (result?.debug?.forward.length ?? 0) + (result?.debug?.backward.length ?? 0)
      for (const id of ['frontier-0', 'frontier-1']) {
        map.setPaintProperty(id, 'circle-radius', ch ? RANK_RADIUS : radiusFor(n))
      }
    })
  }, [result])

  useEffect(() => {
    whenReady({ map: mapRef, loaded: loadedRef, pending: pendingRef }, (map) => setData(map, 'snap', snapGeoJSON(result, a, b)))
  }, [result, a, b])

  // Hierarchy overlay: data, visibility.
  useEffect(() => {
    whenReady({ map: mapRef, loaded: loadedRef, pending: pendingRef }, (map) => setData(map, 'hier', hierarchyGeoJSON(hierarchy)))
  }, [hierarchy])

  useEffect(() => {
    whenReady({ map: mapRef, loaded: loadedRef, pending: pendingRef }, (map) =>
      map.setLayoutProperty('hier', 'visibility', showHierarchy && hierarchy ? 'visible' : 'none'),
    )
  }, [showHierarchy, hierarchy])

  // Contraction replay: junctions disappear from least to most important,
  // the order in which preprocessing removes them.
  useEffect(() => {
    if (hierReplay === null || !hierarchy) return
    const minRank = hierarchy.min_rank
    let raf = 0
    const render = () => {
      const map = mapRef.current
      if (!map || !loadedRef.current) {
        raf = requestAnimationFrame(render)
        return
      }
      const p = Math.min(1, (performance.now() - hierReplay) / REPLAY_MS)
      map.setFilter('hier', p >= 1 ? null : ['>=', ['get', 'rank'], minRank + (1 - minRank) * p])
      if (p < 1) raf = requestAnimationFrame(render)
    }
    raf = requestAnimationFrame(render)
    return () => cancelAnimationFrame(raf)
  }, [hierReplay, hierarchy])

  // Playback. Frontier replays reveal settled nodes; the CH story reveals its
  // two search trees, the meeting, and the unpacking stages on a timeline.
  useEffect(() => {
    const d = result?.debug
    const ch = d?.ch
    const tl = ch ? chTimeline(ch) : null
    const fwLen = d?.forward.length ?? 0
    const bwLen = d?.backward.length ?? 0
    const total = d?.total_settled ?? 0
    let raf = 0
    let shownStage = -2
    const render = () => {
      const map = mapRef.current
      if (!map || !loadedRef.current) {
        raf = requestAnimationFrame(render)
        return
      }
      const now = performance.now()
      let finished: boolean
      if (ch && tl) {
        const t = anim.skipped ? tl.total : anim.startedAt === null ? -1 : elapsedSec(anim, now) * anim.pace
        const f = chFrame(tl, ch, t)
        finished = f.done
        map.setFilter('frontier-0', filterFor(0, f.fw))
        map.setFilter('frontier-1', filterFor(1, f.bw))
        map.setFilter('tree-road', treeFilter(f.fw, f.bw, 0))
        map.setFilter('tree-short', treeFilter(f.fw, f.bw, 1))

        // Meeting node: a ring that pulses outward once, then a steady dot.
        const met = f.meet >= 0
        map.setLayoutProperty('meet-dot', 'visibility', met ? 'visible' : 'none')
        map.setLayoutProperty('meet-halo', 'visibility', met && f.meet < 1 ? 'visible' : 'none')
        if (met && f.meet < 1) {
          map.setPaintProperty('meet-halo', 'circle-radius', 8 + 34 * f.meet)
          map.setPaintProperty('meet-halo', 'circle-stroke-opacity', 0.9 * (1 - f.meet))
        }

        // Unpacking stages. Only touch the sources when the stage changes.
        if (f.stage !== shownStage) {
          shownStage = f.stage
          const last = f.stage === tl.stages - 1
          if (f.stage >= 0) {
            const sd = stageGeoJSON(ch, f.stage)
            setData(map, 'stage', sd.line)
            setData(map, 'stagepts', sd.pts)
          } else {
            setData(map, 'stage', EMPTY)
            setData(map, 'stagepts', EMPTY)
          }
          const showStage = f.stage >= 0 && !last
          map.setLayoutProperty('stage-line', 'visibility', showStage ? 'visible' : 'none')
          map.setLayoutProperty('stage-pts', 'visibility', showStage ? 'visible' : 'none')
        }
        const routeVisible = f.stage === tl.stages - 1
        map.setLayoutProperty('route', 'visibility', routeVisible ? 'visible' : 'none')
        map.setLayoutProperty('route-casing', 'visibility', routeVisible ? 'visible' : 'none')
        if (progressRef.current) progressRef.current.textContent = anim.startedAt === null && !anim.skipped ? '' : chPhaseLabel(tl, f)
      } else {
        let frac = 1
        if (!anim.skipped && total > 0) {
          frac = anim.startedAt === null ? 0 : Math.min(1, elapsedSec(anim, now) * (anim.rate / total))
        }
        finished = frac >= 1
        map.setFilter('frontier-0', filterFor(0, Math.ceil(frac * fwLen)))
        map.setFilter('frontier-1', filterFor(1, Math.ceil(frac * bwLen)))
        map.setLayoutProperty('route', 'visibility', frac >= 1 ? 'visible' : 'none')
        map.setLayoutProperty('route-casing', 'visibility', frac >= 1 ? 'visible' : 'none')
        if (progressRef.current) {
          progressRef.current.textContent = total
            ? `${Math.round(frac * total).toLocaleString()} / ${total.toLocaleString()} settled`
            : ''
        }
      }
      if (!finished && isRunning(anim)) raf = requestAnimationFrame(render)
    }
    raf = requestAnimationFrame(render)
    return () => cancelAnimationFrame(raf)
  }, [result, anim])

  return (
    <div className="map-pane">
      <div className="map-title">
        <span>{title}</span>
        <span className="progress" ref={progressRef} aria-live="off" />
      </div>
      <div className="map" ref={containerRef} role="application" aria-label={`${title} map. Click to set start and end points.`} />
    </div>
  )
}
