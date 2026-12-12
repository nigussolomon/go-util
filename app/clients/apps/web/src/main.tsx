import { StrictMode } from "react"
import { createRoot } from "react-dom/client"

import { Provider, store } from "@workspace/api"
import { applyTheme, currentTheme } from "@workspace/theme"
import "@workspace/ui/globals.css"
import { App } from "./App.tsx"
import { ThemeProvider } from "@/components/theme-provider.tsx"
import { applyClientConfig } from "@/config/client-config.ts"

applyClientConfig()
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
