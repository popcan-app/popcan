import type { SearchRow } from "../settings/search-row"

export const ADDRESS_ROWS: readonly SearchRow[] = [
  { page: "address", label: "settings.network.publicAddress.label", words: "settings.map.find.publicAddress" },
  { page: "address", label: "settings.network.pagesAddress.label" },
  { page: "address", label: "settings.network.proxy.label" },
  { page: "address", label: "settings.network.check.label" },
  { page: "address", label: "settings.network.tunnel.title", words: "settings.map.find.tunnel" },
]
