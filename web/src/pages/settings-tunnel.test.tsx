import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { TunnelOverview } from "../api/api.gen"
import { TunnelRows } from "./settings-tunnel"

const tokenUrl = "https://dash.cloudflare.com/"
const draw = (st: TunnelOverview) =>
  renderToStaticMarkup(<TunnelRows st={st} onConnect={() => undefined} onDisconnect={() => undefined} />)

test("without a tunnel there is one way on, and none where containers can't run", () => {
  expect(draw({ state: "off", tokenUrl })).toContain("Connect")
  expect(draw({ state: "off", tokenUrl })).not.toContain('disabled=""')
  const none = draw({ state: "unavailable", tokenUrl })
  expect(none).toContain("run the helper container")
  expect(none).toContain('disabled=""')
})

test("a tunnel shows its names, its state and the way out", () => {
  const html = draw({ state: "connected", panel: "popcan.example.com", pages: "p.example.com", tokenUrl })
  for (const text of ["https://popcan.example.com", "https://p.example.com", "Connected", "Disconnect"])
    expect(html).toContain(text)
  expect(draw({ state: "unfinished", panel: "popcan.example.com", tokenUrl })).toContain("may still be in")
})
