import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// The build goes to ../backend/web/dist, which Go embeds in the binary (//go:embed).
// In development (npm run dev), /api, /media and /docs go to LiteNVR on :8080.
export default defineConfig({
  plugins: [react()],
  base: './',
  build: { outDir: '../backend/web/dist', emptyOutDir: true, chunkSizeWarningLimit: 600 },
  server: {
    proxy: {
      '/api': 'http://localhost:8080',
      '/media': 'http://localhost:8080',
      '/docs': 'http://localhost:8080',
      '/openapi.yaml': 'http://localhost:8080',
    },
  },
})
