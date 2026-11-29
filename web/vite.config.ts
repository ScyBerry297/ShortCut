import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// In development the Vite server proxies /api to the Go server, so the
// browser sees a single origin and no CORS configuration is needed.
// In production the Go server serves web/dist itself (server -static web/dist).
export default defineConfig({
  plugins: [react()],
  // MapLibre GL alone is ~1 MB minified (~350 kB gzipped); the app is a
  // single map page, so splitting it would not reduce what the first view needs.
  build: { chunkSizeWarningLimit: 1600 },
  server: {
    proxy: {
      '/api': 'http://localhost:8080',
      '/healthz': 'http://localhost:8080',
    },
  },
})
