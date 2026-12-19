import { StrictMode } from "react"
import { createRoot } from "react-dom/client"

import { Provider, setPortalId, store } from "@workspace/api"
import { applyTheme, currentTheme } from "@workspace/theme"
import "@workspace/ui/globals.css"
import { App } from "./App.tsx"
import { ThemeProvider } from "@workspace/auth"
import { applyClientConfig, clientConfig, portalConfig } from "@/config/client-config.ts"

applyClientConfig()
setPortalId(portalConfig.id)
applyTheme(
  currentTheme(clientConfig.theme.storageKey, clientConfig.theme.defaultTheme),
  clientConfig.theme.storageKey,
  { persist: false },
)

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <Provider store={store}>
      <ThemeProvider
        defaultTheme={clientConfig.theme.defaultTheme}
        storageKey={clientConfig.theme.storageKey}
        shortcut={clientConfig.theme.themeToggleShortcut}
      >
        <App />
      </ThemeProvider>
    </Provider>
  </StrictMode>,
)
