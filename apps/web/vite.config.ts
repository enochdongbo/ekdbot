import adapter from "@sveltejs/adapter-static";
import tailwindcss from "@tailwindcss/vite";
import { sveltekit } from "@sveltejs/kit/vite";
import { defineConfig } from "vite";

export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    proxy: {
      "/v1": {
        target: "http://127.0.0.1:8080",
        changeOrigin: true
      }
    }
  },
  plugins: [
    tailwindcss(),
    sveltekit({
      adapter: adapter({
        pages: "../../internal/website/public/pages",
        assets: "../../internal/website/public/assets",
        fallback: "index.html",
        precompress: false,
        strict: false
      }),
      compilerOptions: {
        runes: ({ filename }) =>
          filename.split(/[/\\]/).includes("node_modules") ? undefined : true
      }
    })
  ]
});
