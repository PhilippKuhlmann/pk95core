// Standalone build of the PK95 UI kit: npm run ui-kit (writes ui-kit/dist, then
// php artisan pk95:ui-kit adds icons, logos and the HTML templates).
import { defineConfig } from 'vite';
import tailwindcss from '@tailwindcss/vite';
import { fileURLToPath } from 'node:url';

const here = (p) => fileURLToPath(new URL(p, import.meta.url));

export default defineConfig({
    plugins: [tailwindcss()],
    base: './',
    publicDir: false,
    build: {
        outDir: here('./dist'),
        emptyOutDir: false,
        copyPublicDir: false,
        assetsInlineLimit: 0,
        cssCodeSplit: false,
        lib: {
            entry: here('./src/standalone.js'),
            formats: ['iife'],
            name: 'PK95UI',
            fileName: () => 'pk95.js',
            cssFileName: 'pk95',
        },
        rollupOptions: {
            output: {
                assetFileNames: (info) => (info.names?.[0] ?? info.name ?? '').endsWith('.woff2') ? 'fonts/[name][extname]' : '[name][extname]',
            },
        },
    },
});
