// Light/dark theme: the user's choice is remembered in localStorage; the
// default follows the operating system. CSS reads `data-theme` on <html>;
// map layers read the matching palette below (WebGL layers cannot use CSS
// variables), so the two must be kept in step.

import type { StyleSpecification } from 'maplibre-gl'

export type Theme = 'light' | 'dark'

const STORAGE_KEY = 'routing-engine.theme'

export function initialTheme(): Theme {
  try {
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved === 'light' || saved === 'dark') return saved
  } catch {
    // Storage can be unavailable (privacy modes); fall back to the OS setting.
  }
  return window.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

export function saveTheme(t: Theme) {
  try {
    localStorage.setItem(STORAGE_KEY, t)
  } catch {
    // Not persisted; the toggle still works for this visit.
  }
}

/** Colours of everything the app draws on the map, per theme. */
export interface MapPalette {
  fw: string
  bw: string
  route: string
  casing: string
  snap: string
  bbox: string
  meet: string
  meetStroke: string
  stage: string
  stageNew: string
  /** Hierarchy overlay ramp at importance 0, 0.5, 0.9, 0.99 and 1. */
  hier: [string, string, string, string, string]
  background: string
}

export const PALETTES: Record<Theme, MapPalette> = {
  light: {
    fw: '#2563eb',
    bw: '#e8590c',
    route: '#0b8f5b',
    casing: '#ffffff',
    snap: '#6b6b66',
    bbox: '#b9b9b1',
    meet: '#1d1d1b',
    meetStroke: '#ffffff',
    stage: '#c27803',
    stageNew: '#1d1d1b',
    hier: ['#cdd8ee', '#93acd9', '#4d70b4', '#d48806', '#7a2e0e'],
    background: '#f4f3ef',
  },
  dark: {
    fw: '#6aa9ff',
    bw: '#ff9254',
    route: '#34c48b',
    casing: '#111214',
    snap: '#9a9b9f',
    bbox: '#3b3d43',
    meet: '#ffffff',
    meetStroke: '#111214',
    stage: '#f2c14e',
    stageNew: '#ffffff',
    hier: ['#2f466f', '#4a76b8', '#9db4e8', '#ffd166', '#ffffff'],
    background: '#111214',
  },
}

/** A plain background with no tiles: used when no basemap is configured or
 * the configured one fails to load. */
export function blankStyle(t: Theme): StyleSpecification {
  return {
    version: 8,
    sources: {},
    layers: [{ id: 'background', type: 'background', paint: { 'background-color': PALETTES[t].background } }],
  }
}
