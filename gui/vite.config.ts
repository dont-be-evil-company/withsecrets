import tailwindcss from "@tailwindcss/vite";
import type { PluginOption } from "vite";
import { defineConfig } from "vite-plus";
import { sveltekit } from "@sveltejs/kit/vite";

// Skip framework plugins while `vp check` loads this file from the repo root.
// SvelteKit would otherwise look for src/app.html in that root.
function appPlugins(): PluginOption[] {
  const command = process.env.VP_COMMAND;
  if (command === "check" || command === "fmt" || command === "lint" || command === "staged") {
    return [];
  }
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
