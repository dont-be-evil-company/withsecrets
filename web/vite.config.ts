import path from 'node:path';
import tailwindcss from '@tailwindcss/vite';
import type { PluginOption } from 'vite';
import { defineConfig } from 'vite-plus';
import { sveltekit } from '@sveltejs/kit/vite';
import { inlineShikiCodeblocks } from './vite-plugins/inline-shiki-codeblocks.js';
import { generateSearchIndexPlugin } from './vite-plugins/generate-search-index.js';

// `vp` imports this file from the repo root while building its task graph.
// SvelteKit resolves src/app.html from process.cwd(), so start it only when
// the command is running inside this package (for example `vp run build`).
function appPlugins(): PluginOption[] {
	if (path.resolve(process.cwd()) !== import.meta.dirname) return [];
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
