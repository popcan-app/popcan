import {
  AccountMenu,
  IconButton,
  SectionGroup,
  SectionRow,
  SourceList,
  SourceListGroup,
  SourceListItem,
  TaskGroup,
  TaskLink,
  type ShellSection,
} from "@popcan/ui"
import { findLook } from "@popcan/tokens/looks"
import { LifeBuoy, Moon, Plus, Sun } from "lucide-react"
import { lazy, useState } from "react"
import {
  linkAchievements,
  settingsPut,
  usageGet,
  type LinkAchievements,
  type Status,
  type UsageReport,
} from "../api/api.gen"
import { locale, t } from "../i18n"
import { withWords } from "../i18n/load"
import { kitProps } from "../i18n/kit.gen"
import { attempt } from "../lib/act"
import { shortCount } from "../lib/format"
import { otherLook, syncLook } from "../lib/look"
import type { Prefs } from "../lib/prefs"
import { useQuery } from "../lib/use-query"
import { NEW_SKILL_PATH } from "../pages/skills-address"
import {
  PINNED_KEY,
  pinnedSections,
  pinsToKeep,
  sectionOf,
  sectionsIn,
  sectionThere,
  type Section,
  type SectionId,
} from "./sections"
import { money } from "../pages/usage-model"
import { agentPath, recentPath } from "../pages/addresses"
import { HELP_PATH, helpShown, useHelp } from "./help"
import { recentLook } from "./tasks"
import { Later } from "./later"

const SkillsTree = lazy(withWords(() => import("../pages/skills-tree").then((m) => ({ default: m.SkillsTree }))))

export type Go = (path: string) => void

const PHONE_DOTS = { on: "ok", starting: "busy", off: "off", failed: "error" } as const

export function shellSection(s: Section, status: Status | undefined): ShellSection {
  const Icon = s.icon
  const count = s.countKey ? (status?.counts[s.id] ?? 0) : 0
  return {
    id: s.id,
    label: t(`shell.section.${s.id}`),
    icon: <Icon />,
    href: s.path,
    count,
    countLabel: s.countKey && count > 0 ? t(s.countKey, { count }) : undefined,
    status:
      s.id === "phone" && status
        ? status.phoneAway
          ? {
              status: status.phoneAway === "line" ? "error" : "warn",
              label: t(`shell.phoneAway.${status.phoneAway}`),
            }
          : { status: PHONE_DOTS[status.phone], label: t(`shell.phone.${status.phone}`) }
        : undefined,
  }
}

/** The row that stands for a section which has none of its own: what sets up the phone is found under Phone. */
export function rowOf(section: SectionId | undefined): SectionId | undefined {
  return section && sectionOf(section).placement === "phoneSetup" ? "phone" : section
}

export interface Pins {
  prefs: Prefs | undefined
  setPinned: (ids: readonly string[]) => void
}

export function usePins(prefs: Prefs | undefined, reload: () => void): Pins {
  const [chosen, setChosen] = useState<string>()
  if (chosen !== undefined && prefs?.[PINNED_KEY] === chosen) setChosen(undefined)
  return {
    prefs: chosen === undefined ? prefs : { ...prefs, [PINNED_KEY]: chosen },
    setPinned: (ids) => {
      const value = ids.join(",")
      setChosen(value)
      void attempt(() => settingsPut({ key: PINNED_KEY }, { value }).then(reload)).then((saved) => {
        if (!saved) setChosen((now) => (now === value ? undefined : now))
      })
    },
  }
}

export function Everyday({
  status,
  failed,
  section,
  location,
  pins,
  go,
}: {
  status: Status | undefined
  failed: boolean
  section: SectionId | undefined
  location: string
  pins: Pins
  go: Go
}) {
  const current = rowOf(section)
  const tasks = status?.tasks ?? []
  const missing = status ? status.tasksFailed : failed
  return (
    <SourceList label={t("shell.nav.label")} className="gap-4">
      <SourceListGroup>
        {sectionsIn("main")
          .filter((s) => s.id !== "inbox")
          .map((s) => (
            <SectionRow key={s.id} section={shellSection(s, status)} selected={s.id === current} />
          ))}
      </SourceListGroup>
      <SectionGroup
        {...kitProps.sectionGroup}
        label={t("shell.group.yours")}
        sections={sectionsIn("yours")
          .filter((s) => sectionThere(s.id, status))
          .map((s) => shellSection(s, status))}
        pinned={pinnedSections(pins.prefs)
          .filter((s) => sectionThere(s.id, status))
          .map((s) => s.id)}
        onPinnedChange={(ids) => pins.setPinned(pinsToKeep(ids, pins.prefs, status))}
        current={current}
      />
      <TaskGroup
        {...kitProps.taskGroup}
        emptyLabel={status ? kitProps.taskGroup.emptyLabel : t("app.loading")}
        onNew={() => go(agentPath(""))}
        viewAllHref={sectionOf("tasks").path}
        viewAllSelected={location === sectionOf("tasks").path}
      >
        {tasks.map((r) => {
          const href = recentPath(r)
          return (
            <TaskLink
              {...kitProps.taskLink}
              key={r.id}
              title={r.title}
              {...recentLook(r.state)}
              href={href}
              selected={href === location}
            />
          )
        })}
        {missing ? (
          <li key="failed" role="alert" className="px-2 py-1.5 text-sm text-danger">
            {t("shell.tasks.failed")}
          </li>
        ) : null}
      </TaskGroup>
    </SourceList>
  )
}

const plus = <Plus />

export function Develop({
  status,
  section,
  go,
}: {
  status: Status | undefined
  section: SectionId | undefined
  go: Go
}) {
  return (
    <div className="grid min-w-0 gap-4">
      <SourceList label={t("shell.group.develop")}>
        <SourceListGroup>
          <SourceListItem size="nav" icon={plus} label={t("skillsp.new.title")} href={NEW_SKILL_PATH} />
          {sectionsIn("develop")
            .filter((s) => s.id !== "skills")
            .map((s) => (
              <SectionRow key={s.id} section={shellSection(s, status)} selected={s.id === section} />
            ))}
        </SourceListGroup>
      </SourceList>
      <Later>
        <SkillsTree onOpen={go} />
      </Later>
    </div>
  )
}

const NOTES_MS = 5 * 60_000

/** What today has cost, or its tokens when nothing had a price; nothing on a day without either. */
export function spentNote(report: Pick<UsageReport, "today" | "daily" | "tokensToday"> | undefined) {
  if (!report) return undefined
  const cost = report.daily.reduce((sum, d) => sum + (d.day === report.today ? d.cost : 0), 0)
  if (cost > 0) return t("shell.account.spentToday", { amount: money(cost) })
  return report.tokensToday > 0 ? t("usage.tokens.todayCaption", { tokens: shortCount(report.tokensToday) }) : undefined
}

export function earnedNote(list: Pick<LinkAchievements, "off" | "unlocked" | "items"> | undefined) {
  if (!list || list.off || list.items.length === 0) return undefined
  return t("shell.account.earned", { earned: list.unlocked, total: list.items.length })
}

export function Account({
  status,
  owner,
  reload,
  go,
}: {
  status: Status | undefined
  owner: string | undefined
  reload: () => void
  go: Go
}) {
  const usage = useQuery("shell-usage", () => usageGet({ days: 1 }), NOTES_MS)
  const achievements = useQuery("shell-achievements", () => linkAchievements({ locale }), NOTES_MS)
  const help = useHelp().data
  const answers = help && helpShown(help) ? help.unread : 0
  const notes: Partial<Record<SectionId, string>> = {
    help: answers > 0 ? t("shell.count.help", { count: answers }) : undefined,
    usage: spentNote(usage.data),
    achievements: earnedNote(achievements.data),
  }
  const server = status?.serverName || status?.host
  const next = otherLook()
  const name = findLook(next)?.name ?? next
  const switchLook = async () => {
    const before = status?.look
    syncLook(next)
    if (!(await attempt(() => settingsPut({ key: "appearance.look" }, { value: next }).then(reload)))) syncLook(before)
  }
  return (
    <AccountMenu
      {...kitProps.accountMenu}
      name={owner?.trim() || "Popcan"}
      server={server}
      items={sectionsIn("account")
        .filter((s) => s.id !== "help" || helpShown(help))
        .map((s) => {
          const Icon = s.icon
          const count = s.countKey ? (status?.counts[s.id] ?? 0) : 0
          return {
            id: s.id,
            label: t(`shell.section.${s.id}`),
            icon: <Icon aria-hidden />,
            note: s.countKey && count > 0 ? t(s.countKey, { count }) : notes[s.id],
            separated: s.id === "news",
            onSelect: () => go(s.path),
          }
        })}
      action={
        <>
          {answers > 0 && (
            <IconButton
              label={t("shell.help.unread", { count: answers })}
              className="relative text-primary"
              onClick={() => go(HELP_PATH)}
            >
              <LifeBuoy aria-hidden />
              <span aria-hidden className="absolute end-1 top-1 size-1.5 rounded-full bg-primary" />
            </IconButton>
          )}
          <IconButton label={t("shell.look.switch", { look: name })} onClick={() => void switchLook()}>
            {findLook(next)?.scheme === "dark" ? <Moon aria-hidden /> : <Sun aria-hidden />}
          </IconButton>
        </>
      }
    />
  )
}
