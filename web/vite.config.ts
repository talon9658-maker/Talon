import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

export default defineConfig({
  plugins: [react()],
  build: { license: { fileName: 'third-party-web.md' } },
  server: {
    host: '127.0.0.1',
    proxy: {
      '/api': { target: 'http://127.0.0.1:18760', changeOrigin: true },
      '/ws': { target: 'ws://127.0.0.1:18760', changeOrigin: true, rewriteWsOrigin: true, ws: true },
    },
  },
});
