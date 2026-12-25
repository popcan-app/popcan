import {
  AccountMenu,
  Button,
  FileTree,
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
import { Moon, Plus, Sun } from "lucide-react"
import { useState } from "react"
import { settingsPut, type Status } from "../api/api.gen"
import { t } from "../i18n"
import { kit, kitProps } from "../i18n/kit.gen"
import { attempt } from "../lib/act"
import { otherLook, syncLook } from "../lib/look"
import type { Prefs } from "../lib/prefs"
import { agentPath } from "../pages/home-model"
import { NEW_SKILL_PATH, skillFilePath } from "../pages/skills-address"
import { PINNED_KEY, pinnedSections, sectionOf, sectionsIn, type Section, type SectionId } from "./sections"
import type { SkillTree } from "./skill-tree"
import { recentPath } from "../pages/tasks-model"
import { recentLook } from "./tasks"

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
        ? { status: PHONE_DOTS[status.phone], label: t(`shell.phone.${status.phone}`) }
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
        sections={sectionsIn("yours").map((s) => shellSection(s, status))}
        pinned={pinnedSections(pins.prefs).map((s) => s.id)}
        onPinnedChange={pins.setPinned}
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
  file,
  tree,
  go,
}: {
  status: Status | undefined
  section: SectionId | undefined
  file: string | undefined
  tree: SkillTree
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
      <div className="grid min-w-0">
        <SourceList label={t("shell.section.skills")}>
          <SourceListGroup>
            <SectionRow
              section={shellSection(sectionOf("skills"), status)}
              selected={section === "skills" && file === undefined}
            />
          </SourceListGroup>
        </SourceList>
        {tree.nodes.length > 0 ? (
          <FileTree
            {...kitProps.fileTree}
            label={t("skillsp.files")}
            nodes={tree.nodes}
            statusLabels={kit.gitStatusMark.statusLabels}
            expanded={tree.expanded}
            onExpandedChange={tree.setExpanded}
            selectedId={section === "skills" ? file : undefined}
            onSelect={(id) => go(skillFilePath(id))}
          />
        ) : null}
        {tree.loading ? (
          <p role="status" className="px-2 py-1.5 text-sm text-muted-foreground">
            {t("app.loading")}
          </p>
        ) : null}
        {tree.failed ? (
          <div role="alert" className="grid min-w-0 justify-items-start gap-1.5 px-2 py-1.5 text-sm text-danger">
            {t("shell.develop.files.failed")}
            <Button size="sm" onClick={tree.reload}>
              {t("common.action.retry")}
            </Button>
          </div>
        ) : null}
      </div>
    </div>
  )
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
      items={sectionsIn("account").map((s) => {
        const Icon = s.icon
        const count = s.countKey ? (status?.counts[s.id] ?? 0) : 0
        return {
          id: s.id,
          label: t(`shell.section.${s.id}`),
          icon: <Icon aria-hidden />,
          note: s.countKey && count > 0 ? t(s.countKey, { count }) : undefined,
          separated: s.id === "news",
          onSelect: () => go(s.path),
        }
      })}
      action={
        <IconButton label={t("shell.look.switch", { look: name })} onClick={() => void switchLook()}>
          {findLook(next)?.scheme === "dark" ? <Moon aria-hidden /> : <Sun aria-hidden />}
        </IconButton>
      }
    />
  )
}
