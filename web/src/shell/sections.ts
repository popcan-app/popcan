import {
  Bell,
  Bot,
  Box,
  CalendarDays,
  Code,
  CreditCard,
  Database,
  Folder,
  Globe,
  HardDriveDownload,
  Heart,
  KeyRound,
  LayoutGrid,
  LayoutDashboard,
  ListChecks,
  Mail,
  MessageSquare,
  Newspaper,
  PanelsTopLeft,
  Phone,
  Server,
  Settings,
  Smartphone,
  Trophy,
  Zap,
  type LucideIcon,
} from "lucide-react"
import type { MessageKey } from "../i18n"
import type { Prefs } from "../lib/prefs"

export type SectionId =
  | "home"
  | "inbox"
  | "phone"
  | "apps"
  | "files"
  | "network"
  | "backups"
  | "mail"
  | "sip"
  | "contacts"
  | "calendar"
  | "pages"
  | "wallet"
  | "vault"
  | "data"
  | "agentdata"
  | "agent"
  | "tasks"
  | "skills"
  | "usage"
  | "settings"
  | "achievements"
  | "news"
  | "hosting"
  | "support"

export type Placement = "main" | "yours" | "tasks" | "develop" | "phoneSetup" | "account"

export interface Section {
  id: SectionId
  path: string
  icon: LucideIcon
  placement: Placement
  pinned?: boolean
  countKey?: MessageKey
  agent?: boolean
}

export const SECTIONS: readonly Section[] = [
  { id: "home", path: "/", icon: LayoutDashboard, placement: "main" },
  { id: "inbox", path: "/inbox", icon: Bell, placement: "main", countKey: "shell.count.inbox", agent: true },
  { id: "phone", path: "/phone", icon: Smartphone, placement: "main" },
  { id: "apps", path: "/apps", icon: LayoutGrid, placement: "main" },
  {
    id: "wallet",
    path: "/wallet",
    icon: CreditCard,
    placement: "yours",
    pinned: true,
    countKey: "shell.count.wallet",
    agent: true,
  },
  { id: "mail", path: "/mail", icon: Mail, placement: "yours", pinned: true },
  { id: "sip", path: "/numbers", icon: MessageSquare, placement: "yours", pinned: true, countKey: "shell.count.sip" },
  {
    id: "contacts",
    path: "/contacts",
    icon: Phone,
    placement: "yours",
    pinned: true,
    countKey: "shell.count.contacts",
    agent: true,
  },
  {
    id: "calendar",
    path: "/calendar",
    icon: CalendarDays,
    placement: "yours",
    pinned: true,
    countKey: "shell.count.calendar",
  },
  { id: "files", path: "/files", icon: Folder, placement: "yours", pinned: true },
  { id: "vault", path: "/stash", icon: KeyRound, placement: "yours", pinned: true, countKey: "shell.count.vault" },
  { id: "pages", path: "/pages", icon: PanelsTopLeft, placement: "yours", agent: true },
  { id: "agent", path: "/agent", icon: Bot, placement: "tasks" },
  { id: "tasks", path: "/tasks", icon: ListChecks, placement: "tasks", countKey: "shell.count.tasks" },
  { id: "skills", path: "/skills", icon: Code, placement: "develop", countKey: "shell.count.skills" },
  { id: "agentdata", path: "/agent-data", icon: Box, placement: "develop" },
  { id: "data", path: "/apps-data", icon: Database, placement: "develop" },
  { id: "network", path: "/internet", icon: Globe, placement: "phoneSetup" },
  {
    id: "backups",
    path: "/backups",
    icon: HardDriveDownload,
    placement: "phoneSetup",
    countKey: "shell.count.backups",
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
    countKey: "shell.count.achievements",
  },
  { id: "support", path: "/support", icon: Heart, placement: "account" },
]

export function sectionsIn(placement: Placement): readonly Section[] {
  return SECTIONS.filter((s) => s.placement === placement)
}

export const PINNED_KEY = "panel.pinned"

/** The sections of Yours the sidebar shows; the others stay under More. */
export function pinnedSections(prefs: Prefs | undefined): readonly Section[] {
  const chosen = prefs?.[PINNED_KEY]?.split(",")
  return sectionsIn("yours").filter((s) => (chosen ? chosen.includes(s.id) : s.pinned === true))
}

/** The value of `panel.pinned` after one section is pinned or let go. */
export function withPin(prefs: Prefs | undefined, id: SectionId, pinned: boolean): string {
  const now = new Set(pinnedSections(prefs).map((s) => s.id))
  if (pinned) now.add(id)
  else now.delete(id)
  return sectionsIn("yours")
    .filter((s) => now.has(s.id))
    .map((s) => s.id)
    .join(",")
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
