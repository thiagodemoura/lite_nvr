import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// O build vai para ../backend/web/dist, que o Go embute no binário (//go:embed).
// Em desenvolvimento (npm run dev), /api, /media e /docs vão para o LiteNVR em :8080.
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
