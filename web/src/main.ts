import { createApp } from "vue";
import App from "./App.vue";
import { initializeAppearance } from "./appearance";
import { i18n, initializeI18n } from "./i18n";
import { initializePwa } from "./pwa";
import { initializeViewportLock } from "./viewportLock";
import "./styles.css";
import "./styles-auth.css";
import "./styles-pin.css";
import "./styles-onboarding.css";
import "./styles-modules.css";
import "./styles-settings.css";
import "./styles-unified.css";
import "./styles-controls.css";
import "./styles-motion.css";
import "./styles-ai-features.css";

const releaseViewportLock = initializeViewportLock();
if (import.meta.hot) {
  import.meta.hot.dispose(releaseViewportLock);
}

const app = createApp(App).use(i18n);
void Promise.all([initializeI18n(), initializeAppearance()]).finally(() => {
  initializePwa();
  app.mount("#app");
});
