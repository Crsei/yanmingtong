import { readFileSync } from 'node:fs';
import tailwind from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { defineConfig, type ProxyOptions } from 'vite';

// Only the local server reads these options. The bundle always uses the same
// origin and contains neither private TLS keys nor a configurable API URL.
const origin = new URL(process.env.WEB_ORIGIN ?? 'http://localhost:5173');
const cert = process.env.WEB_TLS_CERT;
const key = process.env.WEB_TLS_KEY;
if (Boolean(cert) !== Boolean(key) || (origin.protocol === 'https:' && !cert)) {
  throw new Error('HTTPS preview requires both WEB_TLS_CERT and WEB_TLS_KEY');
}
const target = process.env.WEB_API_TARGET ?? 'http://127.0.0.1:8080';
const uploadProxy: Record<string, ProxyOptions> = {};
if (process.env.S3_PUBLIC_TLS === 'true' && process.env.S3_ENDPOINT) {
  uploadProxy['/ymt-private/staging/'] = {
    target: `http://${process.env.S3_ENDPOINT}`, changeOrigin: false,
    bypass: req => req.method === 'PUT' ? undefined : false,
  };
}
const serving = {
  host: '127.0.0.1',
  port: Number(origin.port || (origin.protocol === 'https:' ? 443 : 80)),
  strictPort: true,
  https: cert && key ? { cert: readFileSync(cert), key: readFileSync(key) } : undefined,
  proxy: {
    ...uploadProxy,
    '/api/': { target, headers: { 'X-Real-IP': '127.0.0.1' } },
    '/healthz': { target },
  },
};
export default defineConfig({ plugins: [react(), tailwind()], server: serving, preview: serving });
