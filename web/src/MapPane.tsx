import { useEffect, useRef } from 'react'
import { AttributionControl, GeoJSONSource, Map as MapLibreMap, Marker, NavigationControl } from 'maplibre-gl'
import type { ExpressionSpecification, FilterSpecification } from 'maplibre-gl'
import type { Feature, FeatureCollection } from 'geojson'
import type { CHTrace, HierarchyResponse, InfoResponse, LatLon, RouteResponse } from './api'
import { chFrame, chPhaseLabel, chTimeline } from './explain'
import { elapsedSec, isRunning } from './playback'
import type { Animation } from './playback'
import { PALETTES, blankStyle } from './theme'
import { loadBasemap } from './basemap'
import type { MapPalette, Theme } from './theme'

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
  theme: Theme
  onMapClick: (p: LatLon) => void
  onMarkerMoved: (which: 'a' | 'b', p: LatLon) => void
}

/** Source IDs this component owns (re-created after every style change). */
const SOURCES = ['bbox', 'hier', 'frontier', 'tree', 'route', 'snap', 'stage', 'stagepts', 'meet'] as const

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

/** Replaces a source's data. Resolves once MapLibre's worker has processed
 * it, i.e. when the new features can actually be drawn. */
function setData(map: MapLibreMap, id: string, data: FeatureCollection): Promise<void> {
  const src = map.getSource(id)
  if (src instanceof GeoJSONSource) return src.setData(data)
  return Promise.resolve()
}

/** Adds this app's sources and layers on top of the current basemap style. */
function installLayers(map: MapLibreMap, pal: MapPalette) {
  for (const id of SOURCES) {
    if (!map.getSource(id)) map.addSource(id, { type: 'geojson', data: EMPTY })
  }
  map.addLayer({
    id: 'bbox',
    type: 'line',
    source: 'bbox',
    paint: { 'line-color': pal.bbox, 'line-width': 1, 'line-dasharray': [2, 2] },
  })
  // Node importance (hierarchy overlay): faint for side streets, strong for
  // the junctions that contract last.
  map.addLayer({
    id: 'hier',
    type: 'circle',
    source: 'hier',
    layout: { visibility: 'none' },
    paint: {
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 8, 1.1, 14, 2.2, 17, 3.4],
      'circle-opacity': 0.9,
      'circle-color': ['interpolate', ['linear'], ['get', 'rank'], 0, pal.hier[0], 0.5, pal.hier[1], 0.9, pal.hier[2], 0.99, pal.hier[3], 1, pal.hier[4]],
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
      paint: { 'line-color': ['match', ['get', 'd'], 0, pal.fw, pal.bw], 'line-width': width, 'line-opacity': opacity },
    })
  }
  for (const [dir, color] of [
    [0, pal.fw],
    [1, pal.bw],
  ] as const) {
    map.addLayer({
      id: `frontier-${dir}`,
      type: 'circle',
      source: 'frontier',
      filter: filterFor(dir, 0),
      paint: { 'circle-color': color, 'circle-opacity': 0.75, 'circle-radius': radiusFor(Infinity) },
    })
  }
  map.addLayer({
    id: 'snap',
    type: 'line',
    source: 'snap',
    paint: { 'line-color': pal.snap, 'line-width': 1.5, 'line-dasharray': [1, 2] },
  })
  // The route as the hierarchy sees it, then progressively unpacked.
  map.addLayer({
    id: 'stage-line',
    type: 'line',
    source: 'stage',
    layout: { 'line-join': 'round', 'line-cap': 'round', visibility: 'none' },
    paint: { 'line-color': pal.stage, 'line-width': 3, 'line-opacity': 0.95 },
  })
  map.addLayer({
    id: 'stage-pts',
    type: 'circle',
    source: 'stagepts',
    layout: { visibility: 'none' },
    paint: {
      'circle-radius': ['case', ['==', ['get', 's'], 1], 5.5, ['==', ['get', 'n'], 1], 3.2, 2.2],
      'circle-color': ['case', ['==', ['get', 'n'], 1], pal.stageNew, pal.stage],
      'circle-stroke-color': pal.casing,
      'circle-stroke-width': 1,
    },
  })
  map.addLayer({
    id: 'meet-halo',
    type: 'circle',
    source: 'meet',
    layout: { visibility: 'none' },
    paint: {
      'circle-radius': 0,
      'circle-color': pal.meet,
      'circle-opacity': 0,
      'circle-stroke-color': pal.meet,
      'circle-stroke-width': 2,
      'circle-stroke-opacity': 0.8,
    },
  })
  map.addLayer({
    id: 'meet-dot',
    type: 'circle',
    source: 'meet',
    layout: { visibility: 'none' },
    paint: { 'circle-radius': 7, 'circle-color': pal.meet, 'circle-stroke-color': pal.meetStroke, 'circle-stroke-width': 2 },
  })
  map.addLayer({
    id: 'route-casing',
    type: 'line',
    source: 'route',
    layout: { 'line-join': 'round', 'line-cap': 'round', visibility: 'none' },
    paint: { 'line-color': pal.casing, 'line-width': 7 },
  })
  map.addLayer({
    id: 'route',
    type: 'line',
    source: 'route',
    layout: { 'line-join': 'round', 'line-cap': 'round', visibility: 'none' },
    paint: { 'line-color': pal.route, 'line-width': 4 },
  })
}

const vis = (on: boolean) => (on ? 'visible' : 'none')

/** Hides everything that belongs to a query result: the state before
 * playback starts, and while a new result is still being loaded. */
function hideResult(map: MapLibreMap) {
  map.setFilter('frontier-0', filterFor(0, 0))
  map.setFilter('frontier-1', filterFor(1, 0))
  map.setFilter('tree-road', treeFilter(0, 0, 0))
  map.setFilter('tree-short', treeFilter(0, 0, 1))
  for (const id of ['route', 'route-casing', 'meet-dot', 'meet-halo', 'stage-line', 'stage-pts']) {
    map.setLayoutProperty(id, 'visibility', 'none')
  }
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
  theme,
  onMapClick,
  onMarkerMoved,
}: Props) {
  const containerRef = useRef<HTMLDivElement>(null)
  const mapRef = useRef<MapLibreMap | null>(null)
  /** True once the current style is loaded and our layers are installed. */
  const loadedRef = useRef(false)
  const markersRef = useRef<{ a: Marker | null; b: Marker | null }>({ a: null, b: null })
  const progressRef = useRef<HTMLSpanElement>(null)
  // Result data generations: `gen` increments whenever the result sources are
  // replaced; `ready` catches up once MapLibre has processed that data. While
  // they differ, playback draws nothing, so the previous run's points can
  // never show through the new run's filters.
  const genRef = useRef(0)
  const readyRef = useRef(0)
  // Latest props, so a style reload can rebuild every layer from scratch.
  const latest = useRef({ info, result, a, b, hierarchy, showHierarchy, theme })
  const cbRef = useRef({ onMapClick, onMarkerMoved })
  /** Increments per basemap request, so a slow response for a theme the
   * user has already switched away from is ignored. */
  const styleReqRef = useRef(0)
  /** Draws one playback frame now; set by the playback effect. Needed when
   * data finishes loading while playback is paused or already finished. */
  const redrawRef = useRef<() => void>(() => {})
  useEffect(() => {
    cbRef.current = { onMapClick, onMarkerMoved }
    latest.current = { info, result, a, b, hierarchy, showHierarchy, theme }
  })

  // Create the map once.
  useEffect(() => {
    const container = containerRef.current
    if (!container) return
    const startTheme = latest.current.theme
    const map = new MapLibreMap({
      container,
      // Start with a plain background in the right colour; the real basemap
      // replaces it as soon as its style file has been fetched.
      style: blankStyle(startTheme),
      center: [0, 0],
      zoom: 1,
      attributionControl: false,
    })
    map.addControl(new NavigationControl({ showCompass: false }), 'top-right')
    map.addControl(new AttributionControl({ compact: true }), 'bottom-right')
    mapRef.current = map
    sync.maps.add(map)

    let disposed = false
    const req = ++styleReqRef.current
    void loadBasemap(startTheme).then((style) => {
      if (!disposed && styleReqRef.current === req && style.layers.length > 1) {
        loadedRef.current = false
        genRef.current++
        map.setStyle(style, { diff: false })
      }
    })

    // Fires for the first style and after every setStyle (theme switch): the
    // new style has none of our layers, so install them and reload all data.
    map.on('style.load', () => {
      const L = latest.current
      installLayers(map, PALETTES[L.theme])
      loadedRef.current = true
      void setData(map, 'bbox', bboxGeoJSON(L.info))
      void setData(map, 'hier', hierarchyGeoJSON(L.hierarchy))
      map.setLayoutProperty('hier', 'visibility', vis(L.showHierarchy && !!L.hierarchy))
      void setData(map, 'snap', snapGeoJSON(L.result, L.a, L.b))
      loadResult(map, L.result)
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
      disposed = true
      sync.maps.delete(map)
      map.remove()
      mapRef.current = null
      loadedRef.current = false
    }
  }, [sync])

  /** Replaces every result source and starts a new data generation. */
  function loadResult(map: MapLibreMap, r: RouteResponse | null) {
    const gen = ++genRef.current
    hideResult(map)
    const ch = r?.debug?.ch
    const n = (r?.debug?.forward.length ?? 0) + (r?.debug?.backward.length ?? 0)
    for (const id of ['frontier-0', 'frontier-1']) {
      map.setPaintProperty(id, 'circle-radius', ch ? RANK_RADIUS : radiusFor(n))
    }
    Promise.all([
      setData(map, 'frontier', frontierGeoJSON(r)),
      setData(map, 'tree', treeGeoJSON(ch)),
      setData(map, 'route', routeGeoJSON(r)),
      setData(map, 'meet', meetGeoJSON(ch)),
      setData(map, 'stage', EMPTY),
      setData(map, 'stagepts', EMPTY),
    ])
      .then(() => {
        if (genRef.current === gen && mapRef.current === map) {
          readyRef.current = gen
          redrawRef.current()
        }
      })
      .catch(() => {
        // Superseded by a newer update or a style change, which reloads.
      })
  }

  // Theme switch: swap the basemap; 'style.load' then rebuilds our layers in
  // the new palette and reloads their data.
  const shownTheme = useRef(theme)
  useEffect(() => {
    const map = mapRef.current
    if (!map || shownTheme.current === theme) return
    shownTheme.current = theme
    const req = ++styleReqRef.current
    void loadBasemap(theme).then((style) => {
      if (styleReqRef.current !== req || mapRef.current !== map) return
      loadedRef.current = false
      genRef.current++ // nothing is drawn until the reload completes
      map.setStyle(style, { diff: false })
    })
  }, [theme])

  // Fit to the network's bounding box when info arrives.
  useEffect(() => {
    const map = mapRef.current
    if (!info || !map) return
    const [s, w, n, e] = info.bbox
    map.fitBounds([[w, s], [e, n]], { padding: 20, animate: false })
    if (loadedRef.current) void setData(map, 'bbox', bboxGeoJSON(info))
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
        const marker = new Marker({ element: makeMarker(which.toUpperCase(), which), draggable: true })
        marker.on('dragend', () => {
          const ll = marker.getLngLat()
          cbRef.current.onMarkerMoved(which, [ll.lat, ll.lng])
        })
        markersRef.current[which] = marker
        m = marker
      }
      m.setLngLat([p[1], p[0]]).addTo(map)
    }
  }, [a, b])

  // Route, frontier and CH story data (replaced whenever the result changes).
  useEffect(() => {
    const map = mapRef.current
    if (map && loadedRef.current) loadResult(map, result)
  }, [result])

  useEffect(() => {
    const map = mapRef.current
    if (map && loadedRef.current) void setData(map, 'snap', snapGeoJSON(result, a, b))
  }, [result, a, b])

  // Hierarchy overlay: data, visibility.
  useEffect(() => {
    const map = mapRef.current
    if (map && loadedRef.current) void setData(map, 'hier', hierarchyGeoJSON(hierarchy))
  }, [hierarchy])

  useEffect(() => {
    const map = mapRef.current
    if (map && loadedRef.current) map.setLayoutProperty('hier', 'visibility', vis(showHierarchy && !!hierarchy))
  }, [showHierarchy, hierarchy])

  // Contraction replay: junctions disappear from least to most important,
  // the order in which preprocessing removes them.
  useEffect(() => {
    if (hierReplay === null || !hierarchy) {
      const map = mapRef.current
      if (map && loadedRef.current) map.setFilter('hier', null)
      return
    }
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
      // The result's data is still loading (or the style is reloading): draw
      // nothing from it yet, and check again next frame.
      if (readyRef.current !== genRef.current) {
        hideResult(map)
        if (progressRef.current) progressRef.current.textContent = ''
        shownStage = -2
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
        if (!d) frac = 0
        finished = frac >= 1
        // CH-only layers stay hidden for the other algorithms.
        map.setFilter('tree-road', treeFilter(0, 0, 0))
        map.setFilter('tree-short', treeFilter(0, 0, 1))
        for (const id of ['meet-dot', 'meet-halo', 'stage-line', 'stage-pts']) map.setLayoutProperty(id, 'visibility', 'none')
        map.setFilter('frontier-0', filterFor(0, Math.ceil(frac * fwLen)))
        map.setFilter('frontier-1', filterFor(1, Math.ceil(frac * bwLen)))
        map.setLayoutProperty('route', 'visibility', frac >= 1 ? 'visible' : 'none')
        map.setLayoutProperty('route-casing', 'visibility', frac >= 1 ? 'visible' : 'none')
        if (progressRef.current) {
          progressRef.current.textContent = total && (anim.startedAt !== null || anim.skipped)
            ? `${Math.round(frac * total).toLocaleString()} / ${total.toLocaleString()} settled`
            : ''
        }
      }
      if (!finished && isRunning(anim)) raf = requestAnimationFrame(render)
    }
    raf = requestAnimationFrame(render)
    redrawRef.current = () => {
      cancelAnimationFrame(raf)
      raf = requestAnimationFrame(render)
    }
    return () => {
      cancelAnimationFrame(raf)
      redrawRef.current = () => {}
    }
  }, [result, anim])

  const isCH = !!result?.debug?.ch
  const twoWay = isCH || (result?.debug?.backward.length ?? 0) > 0
  return (
    <div className="map-pane">
      <div className="pane-head">
        <h2>{title}</h2>
        <span className="progress" ref={progressRef} aria-live="off" />
      </div>
      <div className="map-wrap">
        <div className="map" ref={containerRef} role="application" aria-label={`${title} map. Click to set start and end points.`} />
        {result && (
          <ul className="legend" aria-label="Legend">
            <li>
              <i className="sw fw" /> {twoWay ? 'from A' : 'explored'}
            </li>
            {twoWay && (
              <li>
                <i className="sw bw" /> from B
              </li>
            )}
            {isCH && (
              <li>
                <i className="sw meet" /> meeting point
              </li>
            )}
            <li>
              <i className="sw route" /> route
            </li>
          </ul>
        )}
      </div>
    </div>
  )
}
