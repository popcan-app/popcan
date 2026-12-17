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

export type SectionId =
  | "home"
  | "inbox"
  | "devices"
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

export interface Section {
  id: SectionId
  path: string
  icon: LucideIcon
  countKey?: MessageKey
  agent?: boolean
}

export interface SectionGroup {
  labelKey?: MessageKey
  sections: readonly Section[]
}

export const SECTION_GROUPS: readonly SectionGroup[] = [
  {
    sections: [
      { id: "home", path: "/", icon: LayoutDashboard },
      { id: "inbox", path: "/inbox", icon: Bell, countKey: "shell.count.inbox", agent: true },
    ],
  },
  {
    labelKey: "shell.group.phones",
    sections: [
      { id: "devices", path: "/devices", icon: Smartphone },
      { id: "apps", path: "/apps", icon: Box, countKey: "shell.count.apps" },
      { id: "files", path: "/files", icon: Folder },
      { id: "network", path: "/internet", icon: Globe },
      { id: "backups", path: "/backups", icon: HardDriveDownload, countKey: "shell.count.backups" },
    ],
  },
  {
    labelKey: "shell.group.people",
    sections: [
      { id: "mail", path: "/mail", icon: Mail, countKey: "shell.count.mail" },
      { id: "sip", path: "/numbers", icon: MessageSquare, countKey: "shell.count.sip" },
      { id: "contacts", path: "/contacts", icon: Phone, countKey: "shell.count.contacts", agent: true },
      { id: "calendar", path: "/calendar", icon: CalendarDays, countKey: "shell.count.calendar" },
    ],
  },
  {
    labelKey: "shell.group.data",
    sections: [
      { id: "pages", path: "/pages", icon: PanelsTopLeft, agent: true },
      { id: "wallet", path: "/wallet", icon: CreditCard, countKey: "shell.count.wallet", agent: true },
      { id: "vault", path: "/stash", icon: KeyRound, countKey: "shell.count.vault" },
      { id: "data", path: "/apps-data", icon: Database },
      { id: "agentdata", path: "/agent-data", icon: Box },
    ],
  },
  {
    labelKey: "shell.group.agents",
    sections: [
      { id: "agent", path: "/agent", icon: Bot },
      { id: "tasks", path: "/tasks", icon: ListChecks, countKey: "shell.count.tasks" },
      { id: "skills", path: "/skills", icon: Code, countKey: "shell.count.skills" },
      { id: "usage", path: "/usage", icon: Zap },
    ],
  },
  {
    labelKey: "shell.group.popcan",
    sections: [
      { id: "settings", path: "/settings", icon: Settings },
      { id: "achievements", path: "/achievements", icon: Trophy, countKey: "shell.count.achievements" },
      { id: "news", path: "/news", icon: Newspaper, countKey: "shell.count.news" },
      { id: "hosting", path: "/hosting", icon: Server },
      { id: "support", path: "/support", icon: Heart },
    ],
  },
]

export const SECTIONS: readonly Section[] = SECTION_GROUPS.flatMap((g) => g.sections)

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
