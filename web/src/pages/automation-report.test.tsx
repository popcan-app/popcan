import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { ReportTable } from "./automation"

test("the report shows every count of a week", () => {
  const html = renderToStaticMarkup(
    <ReportTable
      rows={[
        {
          week: "2026-12-21",
          skill: "com-greenleaf-example",
          runs: 41,
          breaks: 7,
          inFront: 3,
          repairs: 6,
          held: 4,
          cameBack: 2,
          tokensPerRepair: 812,
        },
      ]}
    />,
  )
  for (const text of [
    "2026-12-21",
    "com-greenleaf-example",
    ">41<",
    ">7<",
    ">3<",
    ">6<",
    ">4<",
    ">2<",
    ">812<",
    "Came back",
  ])
    expect(html).toContain(text)
})

test("without runs the report says so", () => {
  expect(renderToStaticMarkup(<ReportTable rows={[]} />)).toContain("Nothing ran in the last weeks")
})
