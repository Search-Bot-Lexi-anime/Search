import { cloudflare } from '@cloudflare/vite-plugin';
import { defineConfig } from 'vite';

// Package the existing Next.js presentation layer. All database, Telegram,
// authorization and business operations remain in the Vercel Go backend.
export default defineConfig({
  publicDir: '.open-next/assets',
  plugins: [cloudflare()],
  build: { sourcemap: false },
});
