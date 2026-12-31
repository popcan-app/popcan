import type { Meta } from "popcan"

export const meta: Meta = {
  name: "Greenleaf",
  app: "com.greenleaf.example",
  description: "Promos from the Greenleaf grocery app",
  needs: ["devices", "devices.control", "db", "widgets", "apps:com.greenleaf.example"],
}

export { promos } from "./promos"
export { settings } from "./settings"
export { today } from "./widgets"
