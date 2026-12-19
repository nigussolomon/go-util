import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig({
  // Relative asset URLs so the SPA works when embedded under /bots/ui/.
  base: './',
  plugins: [react()],
  build: {
    outDir: '../webui',
    emptyOutDir: true,
  },
  server: {
    proxy: {
      '/bots': 'http://localhost:8080',
      '/auth': 'http://localhost:8080',
    },
  },
})
