import { StrictMode } from "react"
import { createRoot } from "react-dom/client"

import { Provider, store } from "@workspace/api"
import { applyTheme, currentTheme } from "@workspace/theme"
import "@workspace/ui/globals.css"
import { App } from "./App"
import { applyClientConfig } from "./config/client-config"

applyClientConfig()
applyTheme(currentTheme())

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <Provider store={store}>
      <App />
    </Provider>
  </StrictMode>,
)
