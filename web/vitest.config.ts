import { fileURLToPath } from 'node:url';
import vue from '@vitejs/plugin-vue';
import vueJsx from '@vitejs/plugin-vue-jsx';
import { defineConfig } from 'vitest/config';

const root = fileURLToPath(new URL('.', import.meta.url));

export default defineConfig({
	root,
	plugins: [vue(), vueJsx()],
	resolve: { alias: { '@': root } },
	test: {
		environment: 'happy-dom',
		globals: true,
	},
});
