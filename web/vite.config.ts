import tailwindcss from '@tailwindcss/vite';
import type { PluginOption } from 'vite';
import { defineConfig } from 'vite-plus';
import { sveltekit } from '@sveltejs/kit/vite';
import { inlineShikiCodeblocks } from './vite-plugins/inline-shiki-codeblocks.js';
import { generateSearchIndexPlugin } from './vite-plugins/generate-search-index.js';

const viteCommands = new Set(['dev', 'build', 'test', 'preview']);

// `vp` loads this file from the repo root for check, fmt, and run.
// SvelteKit would otherwise look for src/app.html in that root.
function appPlugins(): PluginOption[] {
	const command = process.env.VP_COMMAND;
	if (command && !viteCommands.has(command)) return [];
	return [
		generateSearchIndexPlugin(),
		inlineShikiCodeblocks(),
		sveltekit(),
		tailwindcss()
	] as PluginOption[];
}

// `as never` keeps oxlint from comparing vite-plus's config type, which overflows once these imports resolve.
export default defineConfig({
	logLevel: process.env.NODE_ENV === 'production' ? 'silent' : 'info',
	plugins: appPlugins()
} as never);
