import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import { VitePWA } from "vite-plugin-pwa";
import {
  DEFAULT_BACKEND_URL,
  discoverBackendURL,
  parseBackendURL,
} from "./backend-discovery";

const fnosGatewayPrefix = String(
  process.env.VITE_OPENMAILX_GATEWAY_PREFIX ?? "",
)
  .trim()
  .replace(/\/+$/, "");
const fnosGatewayBuild = Boolean(fnosGatewayPrefix);
const configuredBackend = String(process.env.OPENMAILX_BACKEND_URL ?? "").trim();
const backendURL = configuredBackend ? parseBackendURL(configuredBackend) : "";

type MutableProxyOptions = { target?: unknown };

function backendProxyOptions() {
  let serverOptions: MutableProxyOptions | null = null;
  return {
    target: backendURL || DEFAULT_BACKEND_URL,
    // Preserve the browser-facing loopback port so OAuth callbacks return through this proxy.
    changeOrigin: false,
    configure(proxy: { options?: MutableProxyOptions }) {
      serverOptions = proxy.options ?? null;
    },
    // Resolve on every request so a restarted backend or a fallback port is followed
    // without restarting Vite. Explicit OPENMAILX_BACKEND_URL still wins.
    async bypass(
      _request: unknown,
      _response: unknown,
      options: MutableProxyOptions,
    ): Promise<undefined> {
      const target = backendURL || (await discoverBackendURL(process.env));
      options.target = target;
      if (serverOptions) serverOptions.target = target;
      return undefined;
    },
  };
}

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
      "/api": backendProxyOptions(),
      "/healthz": backendProxyOptions(),
      "/oauth": backendProxyOptions(),
      "/openapi.yaml": backendProxyOptions(),
      "/session-config.js": backendProxyOptions(),
      "/mcp": backendProxyOptions(),
    },
  },
});
