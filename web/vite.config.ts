import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// The Go server owns the API. In development, Vite forwards these paths to it
// so the browser sees one origin, just as it does in production.
const goServer = 'http://localhost:8080'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      '/api': goServer,
      '/healthz': goServer,
    },
  },
})
