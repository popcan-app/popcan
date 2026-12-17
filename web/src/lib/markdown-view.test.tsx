import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { MarkdownView } from "./markdown-view"

const draw = (text: string) => renderToStaticMarkup(<MarkdownView text={text} />)

test("nothing an agent writes becomes markup or a picture", () => {
  const html = draw("<script>alert(1)</script>\n\n![x](https://x.example/p.png)\n\n[go](javascript:alert(1))")
  expect(html).not.toContain("<script")
  expect(html).not.toContain("<img")
  expect(html).not.toContain("href")
})

test("a link says which site it leads to and gives nothing away", () => {
  const html = draw("[your bank](https://evil.example/login)")
  expect(html).toContain('href="https://evil.example/login"')
  expect(html).toContain("(evil.example)")
  expect(html).toContain('rel="noopener noreferrer nofollow"')
})
