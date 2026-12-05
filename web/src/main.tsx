import "./app.css"
import { registerCorners } from "@popcan/ui"
import { MotionProvider } from "@popcan/ui/motion"
import { applyLook, defaultLook } from "@popcan/tokens/looks"
import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { App } from "./app"

registerCorners()
const dark = window.matchMedia("(prefers-color-scheme: dark)").matches
applyLook(document.documentElement, dark ? defaultLook.dark : defaultLook.light)

const root = document.getElementById("root")
if (root) {
  createRoot(root).render(
    <StrictMode>
      <MotionProvider>
        <App />
      </MotionProvider>
    </StrictMode>,
  )
}
