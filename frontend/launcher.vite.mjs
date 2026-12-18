import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  root: 'launcher',
  plugins: [vue()],
  build: { outDir: '../../cmd/bambu-deck/panel', emptyOutDir: true },
})
