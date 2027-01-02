import { defineConfig, loadEnv } from 'vite'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'

export default defineConfig(({ mode }) => {
  const fnos = mode === 'fnos'
  const env = loadEnv(mode, '.', '')
  const releaseTag = env.OPENSURGE_RELEASE_TAG?.trim() || 'v0.6.4'

  return {
    plugins: [
      react(),
      fnos && tailwindcss(),
      fnos && {
        name: 'fnos-browser',
        transformIndexHtml: {
          order: 'pre',
          handler: (html) =>
            html
              .replace('/src/main.tsx', '/src/fnos.tsx')
              .replace('<html ', '<html class="fnos" ')
              .replace('#f2f7f4', '#f2f5fa')
              .replace('#fafcfb,#dbf0e6', '#f2f5fa,#dcecff')
              .replace('#31584a', '#14223a')
              .replace(
                '</style>',
                '@media(prefers-color-scheme:dark){html,.startup{background:#0e1016;color:#f0f2ff}}</style>',
              ),
        },
        generateBundle() {
          for (const id of this.getModuleIds()) {
            if (/\/src\/(tray\/|settings\/|hooks\/useDesktopUtilities\.|main\.tsx)/.test(id)) {
              this.error(`Desktop module in fnOS build: ${id}`)
            }
          }
        },
      },
    ],
    define: {
      'import.meta.env.VITE_OPENSURGE_RELEASE_TAG': JSON.stringify(releaseTag),
    },
    build: {
      outDir: fnos ? '../internal/webui/dist-fnos' : '../internal/webui/dist',
      emptyOutDir: true,
    },
    server: {
      port: 5173,
      proxy: {
        '/api': 'http://127.0.0.1:61767',
        '/bootstrap': 'http://127.0.0.1:61767',
      },
    },
  }
})
