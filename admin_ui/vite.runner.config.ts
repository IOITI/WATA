import { readFileSync } from 'node:fs'

import { defineConfig } from 'vite'

import { pinetsFaster } from './vite/pinetsFaster.ts'
import { PINETS_PATCH_TAG, pinetsZoneFormat } from './vite/pinetsZoneFormat.ts'

// The TA engine's Pine runner (src/features/ta/engine/runner.ts) as one file for
// Node, PineTS inside: src/ta_engine/runner/runner.mjs, which the engine starts.
const pinets = JSON.parse(readFileSync(new URL('./node_modules/pinets/package.json', import.meta.url), 'utf8')) as {
  version: string
}

export default defineConfig({
  // PineTS keeps a formatter per time zone (vite/pinetsZoneFormat.ts): its hello says so after the version. And it does
  // the same with less work at each bar (vite/pinetsFaster.ts).
  plugins: [pinetsZoneFormat(), pinetsFaster()],
  define: {
    __PINETS_VERSION__: JSON.stringify(`${pinets.version}+${PINETS_PATCH_TAG}`),
  },
  ssr: {
    // Nothing is installed beside it on the server: everything goes in the file.
    noExternal: true,
    target: 'node',
  },
  build: {
    ssr: 'src/features/ta/engine/runner.ts',
    outDir: '../src/ta_engine/runner',
    emptyOutDir: true,
    target: 'node24',
    copyPublicDir: false,
    rolldownOptions: {
      output: {
        format: 'es',
        entryFileNames: 'runner.mjs',
      },
    },
  },
})
