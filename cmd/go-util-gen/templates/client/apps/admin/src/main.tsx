import { StrictMode } from "react"
import { createRoot } from "react-dom/client"

import { Provider, setPortalId, store } from "@workspace/api"
import { applyTheme, currentTheme } from "@workspace/theme"
import "@workspace/ui/globals.css"
import { App } from "./App.tsx"
import { ThemeProvider } from "@workspace/auth"
import { applyClientConfig } from "@/config/client-config.ts"
import { portalConfig } from "./config/client-config"

applyClientConfig()
setPortalId(portalConfig.id)
applyTheme(currentTheme())

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <Provider store={store}>
      <ThemeProvider>
        <App />
      </ThemeProvider>
    </Provider>
  </StrictMode>,
)
