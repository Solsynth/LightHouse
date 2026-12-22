import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'

// Run from the package root: `bun run catalog:dev` / `bun run catalog:build`.
export default defineConfig({
  root: 'catalog',
  base: './',
  plugins: [vue(), tailwindcss()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
