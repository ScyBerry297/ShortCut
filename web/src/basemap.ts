// Basemap loading for both themes.
//
// We fetch the style JSON ourselves instead of handing MapLibre a URL. The
// reason is error handling: MapLibre reports non-fatal problems (a property
// its validator rejects, a missing sprite icon, a tile request cancelled
// during a theme switch) through the same 'error' event as fatal ones, so
// "any error before load" is not a reliable sign that the basemap is
// unusable. A failed fetch is. Only then do we fall back.
//
// Dark theme: VITE_MAP_STYLE_DARK if it loads; otherwise a night version
// generated from VITE_MAP_STYLE_NIGHT_BASE (or the light style): same tiles,
// recoloured, so dark mode always has a real map if light mode does.

import type { LayerSpecification, StyleSpecification } from 'maplibre-gl'
import { blankStyle } from './theme'
import type { Theme } from './theme'

const env = import.meta.env
const LIGHT_URL = (env.VITE_MAP_STYLE_LIGHT as string | undefined) || (env.VITE_MAP_STYLE as string | undefined) || ''
const DARK_URL = (env.VITE_MAP_STYLE_DARK as string | undefined) || ''
/** The style the night map is generated from (default: the light style).
 * A quiet style such as Positron makes a calmer night map than a detailed
 * one, so the two themes can use different bases. */
const NIGHT_BASE_URL = (env.VITE_MAP_STYLE_NIGHT_BASE as string | undefined) || LIGHT_URL

const FETCH_TIMEOUT_MS = 10000
const cache = new Map<string, Promise<StyleSpecification>>()

function fetchStyle(url: string): Promise<StyleSpecification> {
  let p = cache.get(url)
  if (!p) {
    const ctl = new AbortController()
    const timer = window.setTimeout(() => ctl.abort(), FETCH_TIMEOUT_MS)
    p = fetch(url, { signal: ctl.signal })
      .then((r) => {
        if (!r.ok) throw new Error(`basemap ${url}: HTTP ${r.status}`)
        return r.json() as Promise<StyleSpecification>
      })
      .then((s) => {
        if (s?.version !== 8 || !Array.isArray(s.layers)) throw new Error(`basemap ${url}: not a style`)
        return s
      })
      .finally(() => window.clearTimeout(timer))
    // A failure is not cached, so a later theme switch retries.
    p.catch(() => cache.delete(url))
    cache.set(url, p)
  }
  return p
}

/** The style to show for a theme. Never rejects: the worst case is a blank
 * background in the theme's colour. */
export async function loadBasemap(theme: Theme): Promise<StyleSpecification> {
  if (theme === 'dark' && DARK_URL) {
    try {
      return structuredClone(await fetchStyle(DARK_URL))
    } catch (e) {
      console.warn('Dark basemap failed; deriving one from the light basemap.', e)
    }
  }
  const url = theme === 'dark' ? NIGHT_BASE_URL : LIGHT_URL
  if (!url) return blankStyle(theme)
  try {
    const style = structuredClone(await fetchStyle(url))
    return theme === 'dark' ? nightStyle(style) : style
  } catch (e) {
    console.warn('Basemap failed to load; using a plain background.', e)
    return blankStyle(theme)
  }
}

// ---- night style derived from an OpenMapTiles-schema light style ----
//
// Recolouring by layer role (from the OpenMapTiles source-layer names) gives
// controlled contrast: roads lighter than land, water a muted blue, labels
// legible but quiet. A blanket colour inversion does not: Positron's white
// roads on near-white land become black roads on near-black land.

const NIGHT = {
  background: '#15171b',
  land: '#181b1f',
  park: '#17201b',
  water: '#0f1b29',
  waterway: '#18304a',
  building: '#202328',
  roadMajor: '#626a75',
  roadMid: '#4b525b',
  roadMinor: '#383d45',
  casing: '#15171b',
  rail: '#3a3f46',
  boundary: '#525863',
  text: '#a3a8b0',
  textWater: '#5f86ad',
  halo: '#111214',
}

const roadColor = [
  'match',
  ['get', 'class'],
  ['motorway', 'trunk', 'primary'],
  NIGHT.roadMajor,
  ['secondary', 'tertiary'],
  NIGHT.roadMid,
  NIGHT.roadMinor,
]

type Paint = Record<string, unknown>

export function nightStyle(style: StyleSpecification): StyleSpecification {
  const layers = style.layers.map((layer): LayerSpecification => {
    const l = { ...layer, paint: { ...((layer as { paint?: Paint }).paint ?? {}) } } as LayerSpecification & { paint: Paint }
    const sl = ('source-layer' in l ? (l['source-layer'] as string | undefined) : undefined) ?? ''
    const id = l.id.toLowerCase()
    const p = l.paint
    switch (l.type) {
      case 'background':
        p['background-color'] = NIGHT.background
        break
      case 'raster':
        // Shaded relief: keep a hint of terrain without a bright overlay.
        p['raster-brightness-max'] = 0.35
        p['raster-opacity'] = 0.35
        break
      case 'hillshade':
        p['hillshade-shadow-color'] = '#000000'
        p['hillshade-highlight-color'] = '#2a2e35'
        break
      case 'fill':
        delete p['fill-pattern']
        p['fill-outline-color'] = 'rgba(0,0,0,0)'
        p['fill-color'] =
          sl === 'water' ? NIGHT.water
          : sl === 'park' || id.includes('park') || id.includes('wood') || id.includes('grass') ? NIGHT.park
          : sl === 'building' ? NIGHT.building
          : sl === 'transportation' || sl === 'aeroway' ? NIGHT.roadMinor
          : NIGHT.land
        break
      case 'fill-extrusion':
        p['fill-extrusion-color'] = NIGHT.building
        break
      case 'line':
        delete p['line-pattern']
        p['line-color'] =
          sl === 'waterway' || sl === 'water' ? NIGHT.waterway
          : sl === 'boundary' ? NIGHT.boundary
          : sl === 'transportation' || sl === 'aeroway'
            ? id.includes('casing') ? NIGHT.casing
              : id.includes('rail') || id.includes('transit') ? NIGHT.rail
              : roadColor
          : NIGHT.roadMinor
        break
      case 'symbol':
        p['text-color'] = sl === 'water_name' || sl === 'waterway' ? NIGHT.textWater : NIGHT.text
        p['text-halo-color'] = NIGHT.halo
        if ((l as { layout?: Record<string, unknown> }).layout?.['icon-image']) p['icon-opacity'] = 0.55
        break
      case 'circle':
        p['circle-color'] = NIGHT.roadMid
        break
    }
    return l
  })
  return { ...style, layers }
}
