import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { AgentStatus } from "../../api/api.gen"
import { t } from "../../i18n"
import { ProblemNote } from "./agents"

test("what keeps the agent from running is said with a way to mend it", () => {
  const status = { ready: false, enabled: false, connectionName: "" } as AgentStatus
  const html = renderToStaticMarkup(<ProblemNote status={status} connections={[]} />)
  expect(html).toContain(t("agentp.problem.disabled"))
  expect(html).toContain(t("agentp.problem.fix"))
  expect(renderToStaticMarkup(<ProblemNote status={{ ...status, ready: true }} connections={[]} />)).toBe("")
})
