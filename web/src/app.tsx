import { Empty } from "@popcan/ui"
import { lazy, Suspense, useEffect, type ReactNode } from "react"
import { agreementsGet, sessionState } from "./api/api.gen"
import { onRefused } from "./api/request"
import { AgreementsGate } from "./auth/agreements"
import { SetupOrRecover, SignIn } from "./auth/screens"
import { t } from "./i18n"
import { useDocumentTitle } from "./lib/document-title"
import { tokenOf } from "./lib/help-link"
import { movedTo } from "./lib/moved"
import { match, navigate, useLocation } from "./lib/router"
import { useQuery } from "./lib/use-query"
import { MCP_SIGN_IN_PATH } from "./pages/mcp-sign-in-model"
import { ROUTES } from "./routes"
import { SessionEndWarning } from "./shell/session-end"
import { AlertsLayer } from "./shell/alerts"
import { Commands } from "./shell/commands"
import { FailureLine, PageBoundary, Unreachable } from "./shell/failures"
import { PhoneProvider } from "./shell/phone"
import { StatusProvider } from "./shell/status"

const HelperPage = lazy(() => import("./pages/helper"))
const McpSignInPage = lazy(() => import("./pages/mcp-sign-in"))

const SESSION_TIMEOUT_MS = 10_000

function Loading() {
  return (
    <main aria-busy className="grid h-dvh place-items-center text-sm text-muted-foreground">
      {t("app.loading")}
    </main>
  )
}

function LazyPage({ children }: { children: ReactNode }) {
  return (
    <PageBoundary>
      <Suspense fallback={<Loading />}>{children}</Suspense>
    </PageBoundary>
  )
}

function Router() {
  const location = useLocation()
  const moved = movedTo(location)
  useEffect(() => {
    if (moved) navigate(moved, true)
  }, [moved])
  if (moved) return <Loading />
  for (const r of ROUTES) {
    const m = match(r.path, location)
    if (m) {
      const Page = r.page
      return (
        <LazyPage key={r.section}>
          <Page match={m} />
        </LazyPage>
      )
    }
  }
  return (
    <main className="grid h-dvh place-items-center">
      <Empty title={t("app.notFound")} />
    </main>
  )
}

export function App() {
  const location = useLocation()
  const s = useQuery("session", () => sessionState({ signal: AbortSignal.timeout(SESSION_TIMEOUT_MS) }))
  const { reload } = s
  useEffect(() => onRefused(reload), [reload])
  const signedIn = s.data?.signedIn === true
  const agreements = useQuery(`agreements:gate:${signedIn}`, () =>
    signedIn ? agreementsGet() : Promise.resolve(undefined),
  )
  const path = location.split("?")[0]
  const helpToken = tokenOf(path ?? "")
  useDocumentTitle(
    helpToken
      ? t("a11y.helper.title")
      : !s.data || s.data.signedIn
        ? undefined
        : path === "/setup"
          ? t("auth.setup.title")
          : path === "/recover"
            ? t("auth.recover.title")
            : t("auth.signIn.title"),
  )
  if (helpToken)
    return (
      <LazyPage>
        <HelperPage token={helpToken} />
      </LazyPage>
    )
  if (!s.data) return s.error ? <Unreachable onRetry={s.reload} /> : <Loading />
  if (path === "/setup" || path === "/recover") {
    return (
      <main>
        <SetupOrRecover purpose={path === "/setup" ? "setup" : "recover"} onDone={s.reload} />
      </main>
    )
  }
  if (!s.data.signedIn)
    return (
      <main>
        <SignIn hasOwner={s.data.hasOwner} passkeys={s.data.passkeys} onDone={s.reload} />
      </main>
    )
  if (agreements.loading && !agreements.data && !agreements.error) return <Loading />
  if (agreements.data?.pending)
    return (
      <main>
        <AgreementsGate overview={agreements.data} onDone={agreements.reload} />
      </main>
    )
  if (path === MCP_SIGN_IN_PATH)
    return (
      <LazyPage>
        <McpSignInPage />
      </LazyPage>
    )
  return (
    <StatusProvider>
      <PhoneProvider>
        <Router />
        <Commands />
        <AlertsLayer />
        <div className="pointer-events-none fixed inset-x-0 bottom-9 z-[61] mx-auto grid w-[min(36rem,calc(100vw-2rem))] gap-2">
          <FailureLine key={location} />
          <SessionEndWarning expires={s.data.expires} onChanged={s.reload} />
        </div>
      </PhoneProvider>
    </StatusProvider>
  )
}
