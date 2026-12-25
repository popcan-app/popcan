import { Button, Empty } from "@popcan/ui"
import { useEffect, useRef, useState } from "react"
import { mcpServerSignInFinish } from "../api/api.gen"
import { t } from "../i18n"
import { navigate } from "../lib/router"
import { answerOf, MCP_SIGN_IN_PATH, problemKey, type SignInProblemKey } from "./mcp-sign-in-model"

const back = () => navigate("/settings/agents/servers", true)

export default function McpSignInPage() {
  const [answer] = useState(() => answerOf(window.location.search))
  const [problem, setProblem] = useState<SignInProblemKey | undefined>(
    answer ? undefined : "agentp.mcpServers.oauth.problem.state",
  )
  const started = useRef(false)
  useEffect(() => {
    if (started.current) return
    started.current = true
    navigate(MCP_SIGN_IN_PATH, true)
    if (!answer) return
    mcpServerSignInFinish(answer)
      .then(back)
      .catch((err: unknown) => setProblem(problemKey(err) ?? "agentp.mcpServers.failure.failed"))
  }, [answer])
  if (!problem)
    return (
      <main aria-busy className="grid h-dvh place-items-center text-sm text-muted-foreground">
        {t("agentp.mcpServers.oauth.finishing")}
      </main>
    )
  return (
    <main role="alert" className="grid h-dvh place-items-center">
      <Empty
        title={t("agentp.mcpServers.oauth.failed")}
        description={t(problem)}
        action={
          <Button size="sm" onClick={back}>
            {t("agentp.mcpServers.oauth.back")}
          </Button>
        }
      />
    </main>
  )
}
