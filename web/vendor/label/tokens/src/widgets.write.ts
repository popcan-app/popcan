import { join } from "node:path"
import { widgetPaletteCss } from "./widgets"

await Bun.write(join(import.meta.dir, "widgets.css"), widgetPaletteCss())
