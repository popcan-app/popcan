import { Empty } from "@popcan/ui"
import { Suspense, useEffect } from "react"
import { sessionState } from "./api/api.gen"
import { SetupOrRecover, SignIn } from "./auth/screens"
import { t } from "./i18n"
import { movedTo } from "./lib/moved"
import { match, navigate, useLocation } from "./lib/router"
import { useQuery } from "./lib/use-query"
import { ROUTES } from "./routes"
import { Commands } from "./shell/commands"
import { PhoneProvider } from "./shell/phone"
import { StatusProvider } from "./shell/status"

function Loading() {
  return <div className="grid h-dvh place-items-center text-sm text-muted-foreground">{t("app.loading")}</div>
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
        <Suspense fallback={<Loading />}>
          <Page match={m} />
        </Suspense>
      )
    }
  }
  return (
    <div className="grid h-dvh place-items-center">
      <Empty title={t("app.notFound")} />
    </div>
  )
}

export function App() {
  const location = useLocation()
  const s = useQuery("session", () => sessionState())
  if (!s.data) return <Loading />
  const path = location.split("?")[0]
  if (path === "/setup" || path === "/recover") {
    return <SetupOrRecover purpose={path === "/setup" ? "setup" : "recover"} onDone={s.reload} />
  }
  if (!s.data.signedIn) return <SignIn hasOwner={s.data.hasOwner} passkeys={s.data.passkeys} onDone={s.reload} />
  return (
    <StatusProvider>
      <PhoneProvider>
        <Router />
        <Commands />
      </PhoneProvider>
    </StatusProvider>
  )
}
