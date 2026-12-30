import {
  AppWindow,
  Bell,
  Bot,
  CalendarDays,
  Code,
  CreditCard,
  Database,
  Folder,
  Globe,
  HardDriveDownload,
  Heart,
  House,
  KeyRound,
  LayoutGrid,
  LifeBuoy,
  ListChecks,
  Mail,
  MessageSquare,
  Newspaper,
  Package,
  PanelsTopLeft,
  Server,
  Settings,
  Smartphone,
  Trophy,
  Users,
  Zap,
  type LucideIcon,
} from "lucide-react"
import type { Status } from "../api/api.gen"
import type { MessageKey } from "../i18n"
import type { Prefs } from "../lib/prefs"

export type SectionId =
  | "home"
  | "inbox"
  | "phone"
  | "apps"
  | "files"
  | "storage"
  | "network"
  | "backups"
  | "mail"
  | "calls"
  | "contacts"
  | "calendar"
  | "pages"
  | "wallet"
  | "vault"
  | "data"
  | "agentdata"
  | "browsersessions"
  | "tasks"
  | "skills"
  | "usage"
  | "settings"
  | "achievements"
  | "news"
  | "hosting"
  | "help"
  | "support"

export type Placement = "main" | "yours" | "tasks" | "develop" | "phoneSetup" | "account"

export interface Section {
  id: SectionId
  path: string
  icon: LucideIcon
  placement: Placement
  pinned?: boolean
  countKey?: MessageKey
}

export const SECTIONS: readonly Section[] = [
  { id: "home", path: "/", icon: House, placement: "main" },
  { id: "inbox", path: "/inbox", icon: Bell, placement: "main" },
  { id: "phone", path: "/phone", icon: Smartphone, placement: "main" },
  { id: "apps", path: "/apps", icon: LayoutGrid, placement: "main", countKey: "apps.updates.count" },
  {
    id: "wallet",
    path: "/wallet",
    icon: CreditCard,
    placement: "yours",
    pinned: true,
    countKey: "shell.count.wallet",
  },
  { id: "mail", path: "/mail", icon: Mail, placement: "yours", pinned: true },
  { id: "calls", path: "/calls", icon: MessageSquare, placement: "yours", pinned: true, countKey: "shell.count.calls" },
  {
    id: "contacts",
    path: "/contacts",
    icon: Users,
    placement: "yours",
    pinned: true,
  },
  {
    id: "calendar",
    path: "/calendar",
    icon: CalendarDays,
    placement: "yours",
    pinned: true,
  },
  { id: "files", path: "/files", icon: Folder, placement: "yours", pinned: true },
  { id: "storage", path: "/storage", icon: Package, placement: "yours", pinned: true },
  { id: "vault", path: "/stash", icon: KeyRound, placement: "yours", pinned: true },
  { id: "pages", path: "/pages", icon: PanelsTopLeft, placement: "yours" },
  { id: "tasks", path: "/tasks", icon: ListChecks, placement: "tasks" },
  { id: "skills", path: "/skills", icon: Code, placement: "develop" },
  { id: "agentdata", path: "/agent-data", icon: Bot, placement: "develop" },
  { id: "data", path: "/apps-data", icon: Database, placement: "develop" },
  { id: "browsersessions", path: "/browser-sessions", icon: AppWindow, placement: "develop" },
  { id: "network", path: "/internet", icon: Globe, placement: "phoneSetup" },
  {
    id: "backups",
    path: "/backups",
    icon: HardDriveDownload,
    placement: "phoneSetup",
  },
  { id: "settings", path: "/settings", icon: Settings, placement: "account" },
  { id: "usage", path: "/usage", icon: Zap, placement: "account" },
  { id: "hosting", path: "/hosting", icon: Server, placement: "account" },
  { id: "news", path: "/news", icon: Newspaper, placement: "account", countKey: "shell.count.news" },
  {
    id: "achievements",
    path: "/achievements",
    icon: Trophy,
    placement: "account",
  },
  { id: "help", path: "/help", icon: LifeBuoy, placement: "account" },
  { id: "support", path: "/support", icon: Heart, placement: "account" },
]

export function sectionsIn(placement: Placement): readonly Section[] {
  return SECTIONS.filter((s) => s.placement === placement)
}

/** A section whose part this server does not have is in no list. */
export function sectionThere(id: SectionId, status: Pick<Status, "storage"> | undefined): boolean {
  return id !== "storage" || status?.storage === true
}

export const PINNED_KEY = "panel.pinned"

/** The sections of Yours the sidebar shows; the others stay under More. */
export function pinnedSections(prefs: Prefs | undefined): readonly Section[] {
  const chosen = prefs?.[PINNED_KEY]?.split(",")
  return sectionsIn("yours").filter((s) => (chosen ? chosen.includes(s.id) : s.pinned === true))
}

export function sectionOf(id: SectionId): Section {
  const s = SECTIONS.find((x) => x.id === id)
  if (!s) throw new Error(`unknown section ${id}`)
  return s
}

export function sectionForPath(pathname: string): Section | undefined {
  const path = pathname.split("?")[0] ?? "/"
  if (path === "/") return sectionOf("home")
  return SECTIONS.find((s) => s.path !== "/" && (path === s.path || path.startsWith(`${s.path}/`)))
}

export type ShellMode = "everyday" | "develop"

export function modeOf(id: SectionId): ShellMode {
  return sectionOf(id).placement === "develop" ? "develop" : "everyday"
}

/** What to keep as pinned: the choice, and the pinned sections that are not there now. */
export function pinsToKeep(
  ids: readonly string[],
  prefs: Prefs | undefined,
  status: Pick<Status, "storage"> | undefined,
): readonly string[] {
  const away = pinnedSections(prefs).filter((s) => !sectionThere(s.id, status))
  return [...ids, ...away.map((s) => s.id)]
}

/** The page the mode switch opens: the last one seen in that mode, else its first. */
export function pageOfMode(mode: ShellMode, last: string | null): string {
  const section = last?.startsWith("/") && !last.startsWith("//") ? sectionForPath(last) : undefined
  if (last && section && modeOf(section.id) === mode) return last
  return mode === "develop" ? "/skills" : "/"
}
