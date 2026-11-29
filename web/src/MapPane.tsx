import { useEffect, useRef } from 'react'
import { AttributionControl, GeoJSONSource, Map as MapLibreMap, Marker, NavigationControl } from 'maplibre-gl'
import type { ExpressionSpecification, FilterSpecification, StyleSpecification } from 'maplibre-gl'
import type { Feature, FeatureCollection } from 'geojson'
import type { InfoResponse, LatLon, RouteResponse } from './api'

/** Shared animation clock: every pane reveals nodes at the same rate, so an
 * algorithm that settles 100x more nodes takes 100x longer to finish. */
export interface Animation {
  /** performance.now() when playback started, or null when stopped. */
  startedAt: number | null
  /** Settled nodes revealed per second. */
  rate: number
  /** Show everything immediately. */
  skipped: boolean
}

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
  // Each point carries its index i within its direction's settle order and
  // its direction d (0 forward, 1 backward). Playback only changes a layer
  // filter on i, never the source data.
  d.forward.forEach(([lat, lon], i) =>
    features.push({ type: 'Feature', properties: { i, d: 0 }, geometry: { type: 'Point', coordinates: [lon, lat] } }),
  )
  d.backward.forEach(([lat, lon], i) =>
    features.push({ type: 'Feature', properties: { i, d: 1 }, geometry: { type: 'Point', coordinates: [lon, lat] } }),
  )
  return { type: 'FeatureCollection', features }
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

export default function MapPane({ title, info, result, a, b, anim, sync, onMapClick, onMarkerMoved }: Props) {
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
      map.addSource('bbox', { type: 'geojson', data: EMPTY })
      map.addSource('frontier', { type: 'geojson', data: EMPTY })
      map.addSource('route', { type: 'geojson', data: EMPTY })
      map.addSource('snap', { type: 'geojson', data: EMPTY })
      map.addLayer({
        id: 'bbox',
        type: 'line',
        source: 'bbox',
        paint: { 'line-color': '#3a4150', 'line-width': 1, 'line-dasharray': [2, 2] },
      })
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

  // Route and frontier data.
  useEffect(() => {
    whenReady({ map: mapRef, loaded: loadedRef, pending: pendingRef }, (map) => {
      setData(map, 'frontier', frontierGeoJSON(result))
      setData(map, 'route', routeGeoJSON(result))
      const n = (result?.debug?.forward.length ?? 0) + (result?.debug?.backward.length ?? 0)
      for (const id of ['frontier-0', 'frontier-1']) map.setPaintProperty(id, 'circle-radius', radiusFor(n))
    })
  }, [result])

  useEffect(() => {
    whenReady({ map: mapRef, loaded: loadedRef, pending: pendingRef }, (map) => setData(map, 'snap', snapGeoJSON(result, a, b)))
  }, [result, a, b])

  // Frontier playback: each frame only updates two layer filters.
  useEffect(() => {
    const d = result?.debug
    let raf = 0
    const fwLen = d?.forward.length ?? 0
    const bwLen = d?.backward.length ?? 0
    const total = d?.total_settled ?? 0
    const render = () => {
      const map = mapRef.current
      if (!map || !loadedRef.current) {
        raf = requestAnimationFrame(render)
        return
      }
      let frac = 1
      if (!anim.skipped && total > 0) {
        frac = anim.startedAt === null ? 0 : Math.min(1, ((performance.now() - anim.startedAt) / 1000) * (anim.rate / total))
      }
      map.setFilter('frontier-0', filterFor(0, Math.ceil(frac * fwLen)))
      map.setFilter('frontier-1', filterFor(1, Math.ceil(frac * bwLen)))
      map.setLayoutProperty('route', 'visibility', frac >= 1 ? 'visible' : 'none')
      map.setLayoutProperty('route-casing', 'visibility', frac >= 1 ? 'visible' : 'none')
      if (progressRef.current) {
        progressRef.current.textContent = total
          ? `${Math.round(frac * total).toLocaleString()} / ${total.toLocaleString()} settled`
          : ''
      }
      if (frac < 1 && anim.startedAt !== null) raf = requestAnimationFrame(render)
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
