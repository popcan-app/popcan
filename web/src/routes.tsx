import { lazy, type ComponentType, type LazyExoticComponent } from "react"
import { withWords } from "./i18n/load"
import type { Match } from "./lib/router"
import type { SectionId } from "./shell/sections"

export interface RouteProps {
  match: Match
}

export interface Route {
  path: string
  section: SectionId
  page: LazyExoticComponent<ComponentType<RouteProps>>
}

function page(load: () => Promise<{ default: ComponentType<RouteProps> }>) {
  return lazy(withWords(load))
}

const inboxPage = page(() => import("./pages/requests"))
const backupsPage = page(() => import("./pages/backups"))
const appsPage = page(() => import("./pages/apps"))
const callsPage = page(() => import("./pages/calls"))
const phonePage = page(() => import("./pages/phone"))
const filesPage = page(() => import("./pages/files"))
const storagePage = page(() => import("./pages/storage"))
const agentPage = page(() => import("./pages/agent"))
const pagesPage = page(() => import("./pages/pages"))
const skillsPage = page(() => import("./pages/skills"))
const settingsPage = page(() => import("./pages/settings"))
const tasksPage = page(() => import("./pages/tasks"))

export const ROUTES: readonly Route[] = [
  { path: "/", section: "home", page: page(() => import("./pages/home")) },
  { path: "/inbox", section: "inbox", page: inboxPage },
  { path: "/inbox/:id", section: "inbox", page: inboxPage },
  { path: "/sign-in/:signIn", section: "inbox", page: inboxPage },
  { path: "/apps", section: "apps", page: appsPage },
  { path: "/phone", section: "phone", page: phonePage },
  { path: "/phone/:part", section: "phone", page: phonePage },
  { path: "/apps/updates", section: "apps", page: appsPage },
  { path: "/apps/installed", section: "apps", page: appsPage },
  { path: "/apps/file", section: "apps", page: appsPage },
  { path: "/apps/store/:source/:id", section: "apps", page: appsPage },
  { path: "/apps/server", section: "apps", page: appsPage },
  { path: "/apps/server/mine", section: "apps", page: appsPage },
  { path: "/apps/server/shop/:offer", section: "apps", page: appsPage },
  { path: "/apps/server/more/:offer", section: "apps", page: appsPage },
  { path: "/apps/server/file", section: "apps", page: appsPage },
  { path: "/apps/server/settings", section: "apps", page: appsPage },
  { path: "/apps/server/shared", section: "apps", page: appsPage },
  { path: "/apps/server/app/:server", section: "apps", page: appsPage },
  { path: "/apps/server/away/:away", section: "apps", page: appsPage },
  { path: "/apps/server/app/:server/:part", section: "apps", page: appsPage },
  { path: "/apps/packs", section: "apps", page: appsPage },
  { path: "/apps/packs/sources", section: "apps", page: appsPage },
  { path: "/apps/packs/write", section: "apps", page: appsPage },
  { path: "/apps/packs/share/:share", section: "apps", page: appsPage },
  { path: "/apps/packs/:source/:pack", section: "apps", page: appsPage },
  { path: "/apps/:app", section: "apps", page: appsPage },
  { path: "/apps/:app/:tab", section: "apps", page: appsPage },
  { path: "/files", section: "files", page: filesPage },
  { path: "/files/*", section: "files", page: filesPage },
  { path: "/storage", section: "storage", page: storagePage },
  { path: "/storage/add", section: "storage", page: storagePage },
  { path: "/storage/add/:kind", section: "storage", page: storagePage },
  { path: "/storage/at/:storage", section: "storage", page: storagePage },
  { path: "/storage/bucket/:bucket", section: "storage", page: storagePage },
  { path: "/storage/bucket/:bucket/:tab", section: "storage", page: storagePage },
  { path: "/internet", section: "network", page: page(() => import("./pages/network")) },
  { path: "/backups", section: "backups", page: backupsPage },
  { path: "/backups/:thing", section: "backups", page: backupsPage },
  { path: "/mail", section: "mail", page: page(() => import("./pages/mail")) },
  { path: "/calls", section: "calls", page: callsPage },
  { path: "/calls/:tab", section: "calls", page: callsPage },
  { path: "/calls/talk/:talk", section: "calls", page: callsPage },
  { path: "/contacts", section: "contacts", page: page(() => import("./pages/contacts")) },
  { path: "/calendar", section: "calendar", page: page(() => import("./pages/calendar")) },
  { path: "/pages", section: "pages", page: pagesPage },
  { path: "/pages/:skill/:name", section: "pages", page: pagesPage },
  { path: "/shared-pages", section: "pages", page: pagesPage },
  { path: "/shared-pages/:shared", section: "pages", page: pagesPage },
  { path: "/shared-pages/:shared/:part", section: "pages", page: pagesPage },
  { path: "/wallet", section: "wallet", page: page(() => import("./pages/wallet")) },
  { path: "/stash", section: "vault", page: page(() => import("./pages/stash")) },
  { path: "/apps-data", section: "data", page: page(() => import("./pages/data")) },
  { path: "/agent-data", section: "agentdata", page: page(() => import("./pages/agentdata")) },
  { path: "/browser-sessions", section: "browsersessions", page: page(() => import("./pages/browser-sessions")) },
  { path: "/agent/:id", section: "tasks", page: agentPage },
  { path: "/tasks", section: "tasks", page: tasksPage },
  { path: "/tasks/:id", section: "tasks", page: tasksPage },
  { path: "/skills", section: "skills", page: skillsPage },
  { path: "/skills/*", section: "skills", page: skillsPage },
  { path: "/usage", section: "usage", page: page(() => import("./pages/usage")) },
  { path: "/settings", section: "settings", page: settingsPage },
  { path: "/settings/:tab", section: "settings", page: settingsPage },
  { path: "/settings/:tab/:part", section: "settings", page: settingsPage },
  { path: "/settings/:tab/:part/:item", section: "settings", page: settingsPage },
  { path: "/achievements", section: "achievements", page: page(() => import("./pages/achievements")) },
  { path: "/news", section: "news", page: page(() => import("./pages/news")) },
  { path: "/hosting", section: "hosting", page: page(() => import("./pages/hosting")) },
  { path: "/help", section: "help", page: page(() => import("./pages/help")) },
  { path: "/support", section: "support", page: page(() => import("./pages/support")) },
]
