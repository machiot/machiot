/// <reference types="vitest/config" />
import { fileURLToPath, URL } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: {
    // machiotd serve --dev listens on :8443 without TLS. The Host header is kept
    // (no changeOrigin): the live socket's same-origin check compares Origin
    // with Host, and both are then localhost:5173.
    proxy: { '/api': { target: 'http://localhost:8443', ws: true } },
    // src/api/boards.ts imports ../profiles/*.json.
    fs: { allow: ['.', '../profiles'] },
  },
  test: { environment: 'jsdom', setupFiles: ['./src/test/setup.ts'] },
})
