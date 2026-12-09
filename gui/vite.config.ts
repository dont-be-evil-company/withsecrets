import tailwindcss from "@tailwindcss/vite";
import type { PluginOption } from "vite";
import { defineConfig } from "vite-plus";
import { sveltekit } from "@sveltejs/kit/vite";

const viteCommands = new Set(["dev", "build", "test", "preview"]);

// `vp` loads this file from the repo root for check, fmt, and run.
// SvelteKit would otherwise look for src/app.html in that root.
function appPlugins(): PluginOption[] {
  const command = process.env.VP_COMMAND;
  if (command && !viteCommands.has(command)) return [];
  return [sveltekit(), tailwindcss()] as PluginOption[];
}

// `as never` keeps oxlint from comparing vite-plus's config type, which overflows once these imports resolve.
export default defineConfig({
  plugins: appPlugins(),
  server: {
    proxy: {
      "/api": {
        target: "http://127.0.0.1:11911",
        changeOrigin: true,
      },
    },
  },
} as never);
