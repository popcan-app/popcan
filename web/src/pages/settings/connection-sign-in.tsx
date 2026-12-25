import { Button, buttonVariants, CodeBlock, DeviceCode, Field, Input } from "@popcan/ui"
import { useState } from "react"
import { agentSignIn, agentSignInCancel, agentSignInFinish, type ModelConnection, type SignIn } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy, ErrorLine, errorText } from "../../lib/act"
import { useNow } from "../../lib/use-now"

function TerminalSignIn({ command }: { command: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <details className="min-w-0 text-sm">
      <summary className="w-fit cursor-pointer text-muted-foreground">{t("agentp.ext.signIn.terminal")}</summary>
      <div className="grid min-w-0 gap-1.5 pt-1.5">
        <p>{t("agentp.ext.signIn.terminalHint")}</p>
        <CodeBlock
          {...kitProps.codeBlock}
          label={t("agentp.ext.command")}
          code={command}
          wrap
          maxHeight="sm"
          copied={copied}
          copyLabel={t("common.action.copy")}
          onCopy={(code) => copy(code, () => setCopied(true))}
        />
      </div>
    </details>
  )
}

/** The steps of signing in to an agent app with the page of its maker. */
export function SignInSteps({
  connection: c,
  vendor,
  onDone,
}: {
  connection: ModelConnection
  vendor: string
  onDone: () => void
}) {
  const now = useNow()
  const [page, setPage] = useState<SignIn>()
  const [copied, setCopied] = useState(false)
  const [code, setCode] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const run = (p: Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    p.catch((err: unknown) => {
      setError(
        page && err instanceof ApiError && (err.status === 422 || err.status === 409)
          ? t("agentp.ext.signIn.refused")
          : errorText(err),
      )
      setPage(undefined)
    }).finally(() => {
      setCode("")
      setBusy(false)
    })
  }
  const start = () => {
    setCopied(false)
    run(
      agentSignIn({ id: c.id }).then((p) => {
        setPage(p)
        onDone()
      }),
    )
  }
  const cancel = () => run(agentSignInCancel({ id: c.id }).then(() => setPage(undefined)))
  if (page?.code && !c.signInFailed) {
    const { code: userCode } = page
    return (
      <div className="grid min-w-0 gap-2.5">
        <DeviceCode
          {...kitProps.deviceCode}
          className="gap-2 rounded-xl bg-hover p-5 text-sm max-md:[&_button]:min-h-11"
          userCode={userCode}
          verificationUrl={page.url}
          expiresAt={page.expiresAt * 1000}
          now={now}
          instruction={t("agentp.ext.signIn.deviceHint", { vendor })}
          copied={copied}
          onCopy={(text) => copy(text, () => setCopied(true))}
          onCancel={cancel}
          onRestart={start}
        />
        <ErrorLine text={error} />
      </div>
    )
  }
  return (
    <div className="grid min-w-0 gap-2.5">
      {page && !page.code ? (
        <form
          className="grid min-w-0 gap-2.5"
          onSubmit={(e) => {
            e.preventDefault()
            if (code.trim()) run(agentSignInFinish({ id: c.id }, { code: code.trim() }).then(onDone))
          }}
        >
          <a
            href={page.url}
            target="_blank"
            rel="noreferrer noopener"
            className={buttonVariants({ className: "w-fit max-md:min-h-11" })}
          >
            {t("agentp.ext.signIn.open", { vendor })}
          </a>
          <Field label={t("agentp.ext.signIn.code")} description={t("agentp.ext.signIn.codeHint", { vendor })}>
            <Input
              value={code}
              onChange={(e) => setCode(e.target.value)}
              maxLength={4096}
              autoComplete="off"
              spellCheck={false}
            />
          </Field>
          <div className="flex gap-2">
            <Button type="submit" variant="neutral" className="max-md:min-h-11" disabled={busy || !code.trim()}>
              {t("agentp.ext.signIn.finish")}
            </Button>
            <Button type="button" variant="ghost" className="max-md:min-h-11" disabled={busy} onClick={cancel}>
              {t("agentp.ext.signIn.cancel")}
            </Button>
          </div>
        </form>
      ) : (
        <>
          <p className="text-sm">{t("agentp.ext.signIn.intro", { name: c.name, vendor })}</p>
          {c.signInFailed ? (
            <p role="alert" className="text-sm text-danger">
              {t("agentp.ext.signIn.deviceFailed")}
            </p>
          ) : null}
          <Button variant="neutral" className="w-fit max-md:min-h-11" disabled={busy} onClick={start}>
            {t("agentp.ext.signIn.start")}
          </Button>
        </>
      )}
      <ErrorLine text={error} />
      {c.signInCommand ? <TerminalSignIn command={c.signInCommand} /> : null}
    </div>
  )
}
