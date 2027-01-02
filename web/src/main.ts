import { createApp } from "vue";
import App from "./App.vue";
import { initializeAppearance } from "./appearance";
import { initializeAppearanceSync } from "./appearanceSync";
import { i18n, initializeI18n } from "./i18n";
import { initializePwa } from "./pwa";
import { initializeViewport } from "./viewport";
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

const releaseViewport = initializeViewport();
if (import.meta.hot) {
  import.meta.hot.dispose(releaseViewport);
}

const app = createApp(App).use(i18n);
initializeAppearanceSync();
void Promise.all([initializeI18n(), initializeAppearance()]).finally(() => {
  initializePwa();
  app.mount("#app");
});
