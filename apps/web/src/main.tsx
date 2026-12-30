import { createRoot } from "react-dom/client";
import "./index.css";
import App from "./App";
import { ToastProvider } from "./components/ui/toast";
import { I18nProvider } from "./i18n";
import { followUpdates } from "./lib/app-update";
import { restoreSession } from "./vault";

// Read by the focus-visible variant in index.css. Typing in a text field and a
// lone modifier key leave the modality alone; Tab always means keyboard.
const TEXT_ENTRY = 'textarea, select, [contenteditable], input:not([type="checkbox"], [type="radio"])';
window.addEventListener("pointerdown", () => (document.documentElement.dataset.modality = "pointer"), true);
window.addEventListener(
  "keydown",
  (event) => {
    if (["Control", "Meta", "Alt", "Shift"].includes(event.key)) return;
    if (event.key !== "Tab" && event.target instanceof Element && event.target.matches(TEXT_ENTRY)) return;
    document.documentElement.dataset.modality = "keyboard";
  },
  true,
);

// The routes read isUnlocked() as they render: take back a stored session first.
restoreSession().finally(() =>
  createRoot(document.getElementById("root") as HTMLElement).render(
    <I18nProvider>
      <ToastProvider>
        <App />
      </ToastProvider>
    </I18nProvider>,
  ),
);

// Built by vite.config.ts, absent in dev. Without it (plain HTTP, private window) the app still works online.
if (import.meta.env.PROD && "serviceWorker" in navigator) {
  navigator.serviceWorker
    .register("/sw.js")
    .then(followUpdates)
    .catch(() => {});
}
