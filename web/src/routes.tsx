import { lazy, type ComponentType, type LazyExoticComponent } from "react"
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
  return lazy(load)
}

export const ROUTES: readonly Route[] = [
  { path: "/", section: "home", page: page(() => import("./pages/home")) },
  { path: "/inbox", section: "inbox", page: page(() => import("./pages/inbox")) },
  { path: "/inbox/:id", section: "inbox", page: page(() => import("./pages/inbox")) },
  { path: "/devices", section: "devices", page: page(() => import("./pages/devices")) },
  { path: "/devices/:id", section: "devices", page: page(() => import("./pages/devices")) },
  { path: "/apps", section: "apps", page: page(() => import("./pages/apps")) },
  { path: "/apps/:package", section: "apps", page: page(() => import("./pages/apps")) },
  { path: "/files", section: "files", page: page(() => import("./pages/files")) },
  { path: "/files/*", section: "files", page: page(() => import("./pages/files")) },
  { path: "/internet", section: "network", page: page(() => import("./pages/network")) },
  { path: "/backups", section: "backups", page: page(() => import("./pages/backups")) },
  { path: "/mail", section: "mail", page: page(() => import("./pages/mail")) },
  { path: "/numbers", section: "sip", page: page(() => import("./pages/sip")) },
  { path: "/contacts", section: "contacts", page: page(() => import("./pages/contacts")) },
  { path: "/calendar", section: "calendar", page: page(() => import("./pages/calendar")) },
  { path: "/wallet", section: "wallet", page: page(() => import("./pages/wallet")) },
  { path: "/stash", section: "vault", page: page(() => import("./pages/vault")) },
  { path: "/apps-data", section: "data", page: page(() => import("./pages/data")) },
  { path: "/agent-data", section: "agentdata", page: page(() => import("./pages/agentdata")) },
  { path: "/agent", section: "agent", page: page(() => import("./pages/agent")) },
  { path: "/agent/:id", section: "agent", page: page(() => import("./pages/agent")) },
  { path: "/tasks", section: "tasks", page: page(() => import("./pages/tasks")) },
  { path: "/skills", section: "skills", page: page(() => import("./pages/skills")) },
  { path: "/skills/*", section: "skills", page: page(() => import("./pages/skills")) },
  { path: "/usage", section: "usage", page: page(() => import("./pages/usage")) },
  { path: "/settings", section: "settings", page: page(() => import("./pages/settings")) },
  { path: "/settings/:tab", section: "settings", page: page(() => import("./pages/settings")) },
  { path: "/achievements", section: "achievements", page: page(() => import("./pages/achievements")) },
  { path: "/news", section: "news", page: page(() => import("./pages/news")) },
  { path: "/hosting", section: "hosting", page: page(() => import("./pages/hosting")) },
  { path: "/support", section: "support", page: page(() => import("./pages/support")) },
]
