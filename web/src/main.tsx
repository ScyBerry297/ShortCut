import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { setWorkerUrl } from 'maplibre-gl'
// MapLibre v6 locates its web worker relative to its own module URL, which
// does not survive bundling. Importing the worker with ?url makes Vite emit
// it as an asset and gives us its final URL.
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?url'
// Self-hosted fonts (no third-party font CDN): Inter for text, Bodoni Moda
// italic for the title.
import '@fontsource-variable/inter'
import '@fontsource-variable/bodoni-moda/wght-italic.css'
import 'maplibre-gl/dist/maplibre-gl.css'
import './index.css'
import App from './App.tsx'

setWorkerUrl(workerUrl)

const root = document.getElementById('root')
if (!root) throw new Error('missing #root element')
createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
