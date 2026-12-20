import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { CodeBlock, firstLines } from "./plain-code"

test("plain code keeps the kit's line cap", () => {
  expect(firstLines("a\nb\r\nc\n", 2)).toEqual({ shown: "a\nb", hidden: 1 })
  expect(firstLines("a", 2000)).toEqual({ shown: "a", hidden: 0 })
  const html = renderToStaticMarkup(
    <CodeBlock code={"x\n".repeat(5)} label="Kod" maxLines={3} maxHeight="lg" moreLines={(n) => `+${n}`} />,
  )
  expect(html).toContain('aria-label="Kod"')
  expect(html).toContain("max-h-[32rem]")
  expect(html).toContain("+2")
  expect(html).not.toContain("x\nx\nx\nx")
})
