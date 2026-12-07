import { bindings, defineConfig } from 'cf/config';

export default defineConfig({
  worker: {
    name: process.env.CLOUDFLARE_WORKER_NAME || 'lexi-anime-web',
    compatibilityDate: '2026-12-07',
    compatibilityFlags: ['nodejs_compat'],
    entrypoint: './.open-next/worker.js',
    env: {
      ASSETS: bindings.assets(),
      GO_API_URL: bindings.text(process.env.GO_API_URL || 'https://search-searchbot0.vercel.app'),
      NEXT_PUBLIC_SITE_URL: bindings.text(process.env.NEXT_PUBLIC_SITE_URL || ''),
    },
    observability: { enabled: true, traces: { enabled: true } },
  },
});
