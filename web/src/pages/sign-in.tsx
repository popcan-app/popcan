import { ScrollArea } from "@popcan/ui"
import { t } from "../i18n"
import { PageShell } from "../shell/page-shell"
import { useShellStatus } from "../shell/status"
import { SignInPanel } from "./sign-in-panel"

/** Where a client without cards sends the owner: one request and nothing else. */
export function SignInPage({ id }: { id: string }) {
  const shell = useShellStatus()
  return (
    <PageShell section="inbox" title={t("signin.title")} subtitle={t("signin.subtitle")}>
      <ScrollArea label={t("signin.title")} className="h-full min-h-0">
        <div className="grid max-w-140 min-w-0 px-4.5 py-4">
          <SignInPanel id={id} onDone={shell.reload} />
        </div>
      </ScrollArea>
    </PageShell>
  )
}
