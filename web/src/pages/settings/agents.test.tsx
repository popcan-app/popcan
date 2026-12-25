import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { AgentStatus, ExternalServer, ModelConnection } from "../../api/api.gen"
import { t } from "../../i18n"
import { connectedCount, ProblemNote } from "./agents"

test("what keeps the agent from running is said with a way to mend it", () => {
  const status = { ready: false, enabled: false, connectionName: "" } as AgentStatus
  const html = renderToStaticMarkup(<ProblemNote status={status} connections={[]} />)
  expect(html).toContain(t("agentp.problem.disabled"))
  expect(html).toContain(t("agentp.problem.fix"))
  expect(renderToStaticMarkup(<ProblemNote status={{ ...status, ready: true }} connections={[]} />)).toBe("")
})

const model = (over: object) => ({ kind: "model", provider: "openai", keySet: true, ...over }) as ModelConnection
const server = (over: object) =>
  ({ enabled: true, checkedAt: 1, tools: [{ state: "ok" }], ...over }) as unknown as ExternalServer

test("only what can be used now counts as connected", () => {
  const models = [
    model({}),
    model({ keySet: false }),
    model({ testedAt: 1, testOk: false }),
    model({ kind: "external", state: "ready" }),
    model({ kind: "external", state: "sign-in" }),
  ]
  const servers = [
    server({}),
    server({ tools: [{ state: "new" }] }),
    server({ enabled: false }),
    server({ error: "reach" }),
    server({ checkedAt: 0 }),
    server({ signIn: { state: "expired" } }),
  ]
  expect(connectedCount(models, [])).toBe(2)
  expect(connectedCount([], servers)).toBe(2)
})
