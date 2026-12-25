import type { AgentStatus } from "../../api/api.gen"
import { t } from "../../i18n"
import type { Problem } from "../agent-model"

/** Why the agent cannot run now, in a sentence. */
export function problemText(problem: Problem, status: Pick<AgentStatus, "connectionName"> | undefined): string {
  return problem === "external"
    ? t("agentp.problem.external", { name: status?.connectionName ?? "" })
    : t(`agentp.problem.${problem}`)
}
