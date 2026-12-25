import { expect, test } from "bun:test"
import type { ReactNode } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import { StatusProvider } from "../shell/status"
import BackupsPage from "./backups"
import NetworkPage from "./network"

const draw = (node: ReactNode) => renderToStaticMarkup(<StatusProvider>{node}</StatusProvider>)

test("Internet and Backups lead back to the phone", () => {
  for (const page of [
    <NetworkPage key="n" match={{ params: {}, query: new URLSearchParams() }} />,
    <BackupsPage key="b" />,
  ])
    expect(draw(page)).toContain('aria-label="Back to the phone"')
})
