import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { SourceRow } from "./skills-sources"
import { sourceLine } from "./skills-sources-model"

const now = new Date(2026, 11, 23, 12, 0, 0).getTime()
const draw = (canRun: boolean) => {
  const line = sourceLine(
    {
      source: "forecast",
      every: "30m",
      state: "broken",
      reason: "code",
      updatedAt: now / 1000 - 600,
      nextAt: now / 1000 + 1200,
      attempts: 1,
      running: false,
      canRun,
      paused: false,
    },
    now,
  )
  const html = renderToStaticMarkup(<SourceRow line={line} starting={false} disabled={false} onRun={() => {}} />)
  return { line, html }
}

test("a source shows its state, times, the reason of its failure and a way to run it", () => {
  const { line, html } = draw(true)
  for (const text of [line.name, line.state, line.every, line.last, line.next, line.error])
    expect(html).toContain(text!)
  expect(html).toContain("<button")
  expect(html).not.toContain('disabled=""')
})

test("a source that cannot run has its button off", () => {
  expect(draw(false).html).toContain('disabled=""')
})
