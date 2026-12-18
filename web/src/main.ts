import { createApp } from "vue";
import App from "./App.vue";
import { i18n, initializeI18n } from "./i18n";
import "./styles.css";
import "./styles-auth.css";
import "./styles-pin.css";
import "./styles-onboarding.css";
import "./styles-modules.css";
import "./styles-settings.css";

const app = createApp(App).use(i18n);
void initializeI18n().finally(() => app.mount("#app"));
