import { settingsPut } from "../../api/api.gen"
import { nameOf } from "./address-model"

export interface Addresses {
  panel: string
  pages: string
  proxy: string
}

const put = (key: string, value: string) => settingsPut({ key }, { value })

/** The server never takes one name for both addresses, so the pages let go of a name before Popcan gets it. */
export async function saveAddresses(was: Addresses, next: Addresses): Promise<void> {
  let { pages } = was
  if (pages && nameOf(pages) === nameOf(next.panel)) {
    await put("server.pagesOrigin", "")
    pages = ""
  }
  if (next.panel !== was.panel) await put("server.origin", next.panel)
  if (next.pages !== pages) await put("server.pagesOrigin", next.pages)
  if (next.proxy !== was.proxy) await put("server.proxy", next.proxy)
}

/** The address of Popcan goes last, because this browser may have come by it. */
export async function clearAddresses(was: Addresses): Promise<void> {
  if (was.pages) await put("server.pagesOrigin", "")
  if (was.proxy) await put("server.proxy", "")
  await put("server.origin", "")
}
