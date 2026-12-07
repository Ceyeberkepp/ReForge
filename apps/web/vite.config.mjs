import { defineConfig } from 'vite';

// Production browser code is minified. Never distribute debugging maps.
export default defineConfig({
  build: { sourcemap: false, minify: true },
});
