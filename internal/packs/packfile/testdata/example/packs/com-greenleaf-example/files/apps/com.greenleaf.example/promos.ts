import { checkpoint, devices, fn, s, step } from "popcan"
import { data } from "./db"
import { fromScreen } from "./parse"
import { settings } from "./settings"
import type { Node } from "./types"

const app = "com.greenleaf.example"
const tab = { id: "tab_promos" }

export const promos = fn(
  {
    why: "List the current promos of the Greenleaf app",
    needs: ["devices", "devices.control", "db", `apps:${app}`],
    mutates: true,
    returns: s.array(s.object({ title: s.string(), until: s.string() })),
  },
  async () => {
    step("Open Greenleaf")
    devices.launch(0, app)
    checkpoint("The tabs are there", { ui: tab, hint: "Signed out, or the tabs changed" })
    step("Open the promos")
    devices.act(0, tab, { kind: "click" })
    checkpoint("The promos are open", { ui: { id: "promo_list" } })
    const found = fromScreen(devices.tree(0) as Node, settings.get("only"))
    data.exec("delete from promos")
    data.tables.promos.upsert(found)
    return found
  },
)
