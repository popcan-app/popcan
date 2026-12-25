import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { ApiError } from "../../api/request"
import { aliasError, AliasRows } from "./mail-alias-service"

const noop = () => undefined
const draw = (props: Partial<Parameters<typeof AliasRows>[0]>) =>
  renderToStaticMarkup(
    <AliasRows
      st={{ service: "none", domain: "" }}
      domains={undefined}
      problem={undefined}
      onConnect={noop}
      onDisconnect={noop}
      onDomain={noop}
      {...props}
    />,
  )

test("without a service there is one way on", () => {
  const html = draw({})
  expect(html).toContain("No alias service")
  expect(html).toContain("Connect")
  expect(html).not.toContain("New aliases on")
})

test("a service shows its name, the domain and what is wrong", () => {
  const html = draw({ st: { service: "addy", domain: "own.example" }, problem: "The service does not answer" })
  for (const text of ["addy.io", "Disconnect", "New aliases on", "The service does not answer"])
    expect(html).toContain(text)
})

test("a problem is said in Popcan's words", () => {
  expect(aliasError(new ApiError(422, "x", [], { code: "key" }))).toContain("this key")
  expect(aliasError(new ApiError(422, "x", [], { code: "surprise" }))).toContain("went wrong")
  expect(aliasError(undefined)).toContain("went wrong")
})
