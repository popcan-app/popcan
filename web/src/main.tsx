import "./app.css"
import { registerCorners } from "@popcan/ui"
import { MotionProvider } from "@popcan/ui/motion"
import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { App } from "./app"
import { applyInitialLook } from "./lib/look"

registerCorners()
applyInitialLook()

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
