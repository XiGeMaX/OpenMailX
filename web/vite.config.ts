import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import { VitePWA } from "vite-plugin-pwa";

const fnosGatewayPrefix = String(
  process.env.VITE_OPENMAILX_GATEWAY_PREFIX ?? "",
)
  .trim()
  .replace(/\/+$/, "");
const fnosGatewayBuild = Boolean(fnosGatewayPrefix);

export default defineConfig({
  base: fnosGatewayBuild ? `${fnosGatewayPrefix}/` : "/",
  plugins: [
    vue(),
    VitePWA({
      disable: fnosGatewayBuild,
      registerType: "prompt",
      injectRegister: false,
      manifest: false,
      workbox: {
        globPatterns: ["**/*.{js,css,html,ico,png,svg,webmanifest,yaml,woff2}"],
        maximumFileSizeToCacheInBytes: 4 * 1024 * 1024,
        cleanupOutdatedCaches: true,
        clientsClaim: false,
        skipWaiting: false,
        navigateFallback: "index.html",
        navigateFallbackDenylist: [
          /^\/api\//,
          /^\/mcp(?:\/|$)/,
          /^\/oauth\//,
          /^\/healthz$/,
          /^\/session-config\.js$/,
        ],
        // Mail data and authenticated responses stay out of Cache Storage.
        runtimeCaching: [],
      },
    }),
  ],
  build: {
    target: "es2022",
    sourcemap: false,
    chunkSizeWarningLimit: 900,
  },
  server: {
    host: "127.0.0.1",
    port: 5173,
    proxy: {
      "/api": "http://127.0.0.1:8787",
      "/healthz": "http://127.0.0.1:8787",
      "/session-config.js": "http://127.0.0.1:8787",
      "/mcp": "http://127.0.0.1:8787",
    },
  },
});
