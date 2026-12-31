import { Empty } from "@popcan/ui"
import { lazy, Suspense, useCallback, useEffect, useState, type ReactNode } from "react"
import { agreementsGet, sessionState, signOut } from "./api/api.gen"
import { onRefused } from "./api/request"
import { AsidePage } from "./auth/aside"
import { RecoverLink, SignIn } from "./auth/sign-in"
import { Erased, NoOwner, RestartPage, Unreachable } from "./auth/states"
import { t } from "./i18n"
import { withWords } from "./i18n/load"
import { useAside, type Aside } from "./lib/aside"
import { useDocumentTitle } from "./lib/document-title"
import { useErased } from "./lib/erased"
import { tokenOf } from "./lib/help-link"
import { hasKeptText, holdOpenText } from "./lib/kept-text"
import { endRestart, useRestarting } from "./lib/restart"
import { match, useLocation } from "./lib/router"
import { useQuery } from "./lib/use-query"
import { memberPlace } from "./pages/member/paths"
import { MCP_SIGN_IN_PATH } from "./pages/mcp-sign-in-model"
import { changedServices } from "./pages/agreements-model"
import { ROUTES } from "./routes"
import type { SectionId } from "./shell/sections"
import { SessionEndWarning } from "./shell/session-end"
import { AlertsLayer } from "./shell/alerts"
import { Commands } from "./shell/commands"
import { FailureLine, PageBoundary, PageFailed } from "./shell/failures"
import { PageStandIn } from "./shell/page-shell"
import { HelpProvider } from "./shell/help"
import { PhoneProvider } from "./shell/phone"
import { PushWatch } from "./shell/push-watch"
import { Shell } from "./shell/shell"
import { StatusProvider, useShellStatus } from "./shell/status"

const HelperPage = lazy(withWords(() => import("./pages/helper")))
const SetupPage = lazy(withWords(() => import("./pages/setup")))
const AgreementsGate = lazy(withWords(() => import("./pages/setup/changed")))
const MemberPage = lazy(withWords(() => import("./pages/member")))
const McpSignInPage = lazy(withWords(() => import("./pages/mcp-sign-in")))

const SESSION_TIMEOUT_MS = 10_000

function Loading() {
  return (
    <main aria-busy className="grid h-dvh place-items-center text-sm text-muted-foreground">
      {t("app.loading")}
    </main>
  )
}

/** What stands in the shell while the file of a page is on its way. */
function PageLoading({ section }: { section: SectionId }) {
  return (
    <PageStandIn section={section}>
      <div role="status" className="grid h-full place-items-center text-sm text-muted-foreground">
        {t("app.loading")}
      </div>
    </PageStandIn>
  )
}

function PageBroken({ section }: { section: SectionId }) {
  return (
    <PageStandIn section={section}>
      <PageFailed inside />
    </PageStandIn>
  )
}

function LazyPage({ children }: { children: ReactNode }) {
  return (
    <PageBoundary>
      <Suspense fallback={<Loading />}>{children}</Suspense>
    </PageBoundary>
  )
}

function Panel({ owner }: { owner?: string }) {
  const location = useLocation()
  for (const r of ROUTES) {
    const m = match(r.path, location)
    if (m) {
      const Page = r.page
      return (
        <Shell section={r.section} owner={owner}>
          <PageBoundary key={r.section} fallback={<PageBroken section={r.section} />}>
            <Suspense fallback={<PageLoading section={r.section} />}>
              <Page match={m} />
            </Suspense>
          </PageBoundary>
        </Shell>
      )
    }
  }
  return (
    <Shell section={undefined} owner={owner}>
      <PageStandIn title={t("app.notFound")}>
        <div className="grid h-full place-items-center">
          <Empty title={t("app.notFound")} />
        </div>
      </PageStandIn>
    </Shell>
  )
}

/** Asks a server that stopped answering the panel whether Popcan is on another one now. */
function AsideWatch({ lost, onAside }: { lost: boolean; onAside: (aside: Aside) => void }) {
  const aside = useAside(lost)
  useEffect(() => {
    if (aside) onAside(aside)
  }, [aside, onAside])
  return null
}

function PanelWatch({ onAside }: { onAside: (aside: Aside) => void }) {
  return <AsideWatch lost={useShellStatus().error !== undefined} onAside={onAside} />
}

/** Holds what is typed in the panel before the page of the sign-in takes its place. */
async function askSession() {
  const now = await sessionState({ signal: AbortSignal.timeout(SESSION_TIMEOUT_MS) })
  if (!now.signedIn) holdOpenText()
  return now
}

/** The pages of the people the owner invited stand apart and ask nothing about the owner's panel. */
export function App() {
  const place = memberPlace(useLocation())
  if (!place) return <OwnerApp />
  return (
    <LazyPage>
      <MemberPage place={place} />
    </LazyPage>
  )
}

function OwnerApp() {
  const location = useLocation()
  const s = useQuery("session", askSession)
  const { reload } = s
  const restart = useRestarting()
  const erased = useErased()
  const [aside, setAside] = useState<Aside>()
  const isBack = useCallback(() => {
    setAside(undefined)
    reload()
  }, [reload])
  useEffect(() => onRefused(reload), [reload])
  const signedIn = s.data?.signedIn === true
  const [wasIn, setWasIn] = useState(false)
  if (signedIn && !wasIn) setWasIn(true)
  const agreements = useQuery(`agreements:gate:${signedIn}`, () =>
    signedIn ? agreementsGet() : Promise.resolve(undefined),
  )
  const back = useCallback(() => {
    endRestart()
    reload()
  }, [reload])
  const signInAgain = useCallback(() => {
    holdOpenText()
    void signOut()
      .catch(() => undefined)
      .finally(reload)
  }, [reload])
  const path = location.split("?")[0]
  const helpToken = tokenOf(path ?? "")
  useDocumentTitle(
    helpToken
      ? t("a11y.helper.title")
      : erased
        ? t("settings.erased.title")
        : restart
          ? t("auth.restart.title")
          : path === "/setup"
            ? t("setup.title")
            : !s.data || s.data.signedIn
              ? undefined
              : t(path === "/recover" ? "auth.fresh.title" : "auth.documentTitle.signIn"),
  )
  if (helpToken)
    return (
      <LazyPage>
        <HelperPage token={helpToken} />
      </LazyPage>
    )
  if (erased) return <Erased />
  if (restart) return <RestartPage restart={restart} onBack={back} />
  if (aside) return <AsidePage first={aside} onBack={isBack} />
  if (!s.data)
    return s.error ? (
      <>
        <AsideWatch lost onAside={setAside} />
        <Unreachable error={s.error} onRetry={reload} />
      </>
    ) : (
      <Loading />
    )
  if (path === "/setup" && (signedIn || !s.data.hasOwner || window.location.hash.length > 1))
    return (
      <LazyPage>
        <SetupPage session={s.data} onSession={reload} />
      </LazyPage>
    )
  if (path === "/recover") return <RecoverLink passkeys={s.data.passkeys} signedIn={signedIn} onDone={reload} />
  if (!s.data.hasOwner) return <NoOwner />
  if (!s.data.signedIn)
    return (
      <SignIn passkeys={s.data.passkeys} members={s.data.members} ended={wasIn} kept={hasKeptText()} onDone={reload} />
    )
  if (agreements.loading && !agreements.data && !agreements.error) return <Loading />
  if (agreements.data && changedServices(agreements.data).length > 0)
    return (
      <LazyPage>
        <AgreementsGate overview={agreements.data} onDone={agreements.reload} />
      </LazyPage>
    )
  if (path === MCP_SIGN_IN_PATH)
    return (
      <LazyPage>
        <McpSignInPage />
      </LazyPage>
    )
  return (
    <StatusProvider>
      <PanelWatch onAside={setAside} />
      <PushWatch />
      <PhoneProvider>
        <HelpProvider>
          <Panel owner={s.data.name} />
          <Commands />
        </HelpProvider>
        <AlertsLayer />
        <div className="pointer-events-none fixed inset-x-0 bottom-4 z-[61] mx-auto grid w-[min(36rem,calc(100vw-2rem))] gap-2">
          <FailureLine key={location} />
          <SessionEndWarning expires={s.data.expires} onChanged={reload} onSignIn={signInAgain} />
        </div>
      </PhoneProvider>
    </StatusProvider>
  )
}
