import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import tailwindcss from '@tailwindcss/vite'
import { defineConfig } from 'vitest/config'

const { version } = JSON.parse(readFileSync(resolve(import.meta.dirname, 'package.json'), 'utf8')) as { version: string }
const devHost = '127.0.0.1:5175'
const engine = 'http://127.0.0.1:5176'

export default defineConfig({
  plugins: [tailwindcss()],
  define: { 'import.meta.env.VITE_APP_VERSION': JSON.stringify(version) },
  build: { license: { fileName: 'licenses.txt' } },
  test: { setupFiles: ['./test/setup.ts'] },
  resolve: {
    alias: {
      '@': resolve(import.meta.dirname, 'src'),
    },
  },
  server: {
    host: '127.0.0.1',
    port: 5175,
    cors: false,
    proxy: {
      '^/(api/v1/|auth/callback)': {
        target: engine,
        changeOrigin: true,
        bypass(req) {
          // Never promote a foreign browser origin to the trusted loopback origin.
          const origin = req.headers.origin
          if (req.headers.host !== devHost || (origin !== undefined && origin !== 'http://' + devHost)) return false
          if (origin) req.headers.origin = engine
        },
      },
    },
    strictPort: true,
  },
})
