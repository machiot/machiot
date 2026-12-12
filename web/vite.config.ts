/// <reference types="vitest/config" />
import { fileURLToPath, URL } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: {
    // MACHIOT_API=https://localhost:8443 for an installed machiotd (self-signed TLS, hence secure: false).
    proxy: { '/api': { target: process.env.MACHIOT_API ?? 'http://localhost:8443', ws: true, secure: false } },
    fs: { allow: ['.', '../profiles'] },
  },
  test: { environment: 'jsdom', setupFiles: ['./src/test/setup.ts'] },
})
