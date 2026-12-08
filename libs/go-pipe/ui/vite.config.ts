import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig({
  // Relative asset URLs so the SPA works when embedded under /pipes/ui/.
  base: './',
  plugins: [react()],
  build: {
    outDir: '../webui',
    emptyOutDir: true,
  },
  server: {
    // Dev server proxies API calls to the demo app.
    proxy: { '/pipes': 'http://localhost:8080' },
  },
})
