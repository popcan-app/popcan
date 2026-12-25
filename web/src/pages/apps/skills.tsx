import { AppSkillCard, LinkRow, LinkRowList, LoadError, Panel } from "@popcan/ui"
import { Code } from "lucide-react"
import type { ReactNode } from "react"
import { runsStart, skillsList, type AppRow, type Skill } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import type { Act } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { idleSkills, skillsFor } from "../apps-model"
import { skillPath } from "../skills-model"
import { Title, useReloadOn } from "./parts"

const codeIcon = <Code />

export interface AppSkillsProps {
  row: AppRow
  name: string
  work: Act
  composer?: ReactNode
  onTeach?: () => void
}

/** What agents can do in the app: skills to run at once, the unfinished ones, and the way to write another. */
export function SkillBlock({
  row,
  name,
  work,
  composer,
  onTeach,
  skills,
  failed,
  onRetry,
}: AppSkillsProps & { skills: readonly Skill[] | undefined; failed: boolean; onRetry: () => void }) {
  const title = t("apps.skill.title", { name })
  const links = (
    <LinkRowList>
      {idleSkills(skills ?? [], row.package).map((s) => (
        <LinkRow
          key={s.slug}
          icon={codeIcon}
          label={s.label}
          description={t("apps.skill.notReady")}
          href={skillPath(s.slug)}
        />
      ))}
      <LinkRow icon={codeIcon} label={t("apps.skill.write")} href={skillPath(undefined)} />
    </LinkRowList>
  )
  if (!skills && failed)
    return (
      <Panel as="section" padding="lg" className="gap-3">
        <Title>{title}</Title>
        <LoadError {...kitProps.loadError} title={t("apps.skill.failed")} onRetry={onRetry} />
        {links}
        {composer}
      </Panel>
    )
  const runs = skillsFor(skills ?? [], row.package)
  return (
    <AppSkillCard
      {...kitProps.appSkillCard}
      labels={{ ...kitProps.appSkillCard.labels, title }}
      app={name}
      skills={runs.map((s) => ({
        id: s.id,
        label: s.label,
        description: s.params ? t("apps.skill.needsAnswers") : s.description,
      }))}
      loading={!skills}
      composer={
        <>
          {links}
          {composer}
        </>
      }
      disabledReason={row.enabled || runs.length === 0 ? undefined : t("apps.skill.off")}
      running={work.busy?.startsWith("run:") ? work.busy.slice(4) : undefined}
      onRun={(id) => {
        const s = runs.find((r) => r.id === id)
        if (!s) return
        if (s.params) navigate(skillPath(s.slug))
        else
          work.act(`run:${id}`, () =>
            runsStart({ slug: s.slug, fn: s.fn }, { params: {}, profile: row.user > 0 ? row.user : undefined }),
          )
      }}
      onTeach={onTeach}
    />
  )
}

export function AppSkills({ stamp, ...props }: AppSkillsProps & { stamp: unknown }) {
  const skills = useQuery("apps:skills", () => skillsList())
  useReloadOn(stamp, skills.reload)
  return <SkillBlock {...props} skills={skills.data} failed={skills.error !== undefined} onRetry={skills.reload} />
}
