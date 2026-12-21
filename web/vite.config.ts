import { fileURLToPath } from 'node:url';
import vue from '@vitejs/plugin-vue';
import vueJsx from '@vitejs/plugin-vue-jsx';
import { defineConfig } from 'vite';

const root = fileURLToPath(new URL('.', import.meta.url));
const backend = process.env.VITE_API_TARGET || 'http://127.0.0.1:8092';

export default defineConfig({
	root,
	plugins: [vue(), vueJsx()],
	resolve: { alias: { '@': root } },
	server: {
		proxy: {
			'/luvia': { target: backend, ws: true },
			'/api/': backend,
			'/healthz': backend,
		},
	},
	build: { outDir: 'dist', emptyOutDir: true },
});
