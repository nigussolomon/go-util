import { StrictMode } from "react"
import { createRoot } from "react-dom/client"

import { Provider, setPortalId, store } from "@workspace/api"
import { ThemeProvider } from "@workspace/auth"
import { applyTheme, currentTheme } from "@workspace/theme"
import "@workspace/ui/globals.css"
import { App } from "./App"
import { applyClientConfig, portalConfig } from "./config/client-config"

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
