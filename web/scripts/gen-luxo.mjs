import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { generateSDK } from '@luxojs/vite-plugin';

const scriptDir = fileURLToPath(new URL('.', import.meta.url));
const webRoot = resolve(scriptDir, '..');

await generateSDK(
	{
		schema: '../luxo.schema.json',
		outDir: 'gen/luxo',
	},
	webRoot,
);
console.log('✓ Luxo TypeScript SDK generated in web/gen/luxo');
