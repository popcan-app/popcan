import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { SetupOrRecover, SignIn } from "./screens"

test("signing in is no memory test: password managers fill it and paste works", () => {
  const html = renderToStaticMarkup(<SignIn hasOwner passkeys={0} onDone={() => undefined} />)
  expect(html).toContain('type="password"')
  expect(html).toMatch(/autocomplete="current-password"/i)
  expect(html).not.toMatch(/onpaste|oncopy|autocomplete="off"/i)
})

test("setting a password lets a password manager make one", () => {
  const html = renderToStaticMarkup(<SetupOrRecover purpose="setup" onDone={() => undefined} />)
  expect(html.match(/autocomplete="new-password"/gi)?.length).toBe(2)
  expect(html).not.toMatch(/onpaste|autocomplete="off"/i)
})
