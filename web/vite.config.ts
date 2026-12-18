import react from '@vitejs/plugin-react';
import { defineConfig, type ProxyOptions } from 'vite';

const backend = 'http://127.0.0.1:18760';

const forwardSameOrigin: ProxyOptions['bypass'] = (request) => {
  if (request.headers.origin === 'http://' + request.headers.host) {
    request.headers.origin = backend;
  }
};

export default defineConfig({
  plugins: [react()],
  build: { license: { fileName: 'third-party-web.md' } },
  server: {
    host: '127.0.0.1',
    proxy: {
      '/api': { target: backend, changeOrigin: true, bypass: forwardSameOrigin },
      '/ws': { target: 'ws://127.0.0.1:18760', changeOrigin: true, ws: true, bypass: forwardSameOrigin },
    },
  },
});
