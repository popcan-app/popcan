import {
  AppearancePanel,
  Button,
  Dialog,
  DialogContent,
  Field,
  IconTile,
  InlineConfirm,
  Input,
  LoadError,
  Panel,
  SegmentedControl,
  SegmentedControlItem,
  SettingsGroup,
  SettingsLayout,
  SettingsRow,
  Slider,
  Tag,
  type SettingsSectionItem,
} from "@popcan/ui"
import type { LookId } from "@popcan/tokens/looks"
import {
  Accessibility as AccessibilityGlyph,
  Bell,
  Bot,
  Box,
  Download,
  Eye,
  Globe,
  HardDriveDownload,
  KeyRound,
  Link,
  Mic,
  Moon,
  Plug,
  Search,
  Settings as SettingsGlyph,
  Shield,
  Stethoscope,
  TriangleAlert,
  Wand,
  Webhook,
  Smartphone,
} from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"
import { agentForget, systemAbout, systemDoctor, systemLicences, systemReset, tunnelGet } from "../api/api.gen"
import { type MessageKey, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt } from "../lib/act"
import { download } from "../lib/download"
import { dateTime } from "../lib/format"
import { resolveLook, syncLook } from "../lib/look"
import { APPEARANCE_KEYS, DEFAULT_BLUR, sidebarWidth } from "../lib/prefs"
import { navigate } from "../lib/router"
import { useSettings, type Settings } from "../lib/settings"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { useShellStatus } from "../shell/status"
import { Access, Security } from "./settings-account"
import { AgentSettings, agentPartLabel } from "./settings-agents"
import { panelAddressOk } from "./settings-address-model"
import { ConnectClaude } from "./settings-claude"
import { Accessibility, Voice } from "./settings-accessibility"
import { Integrations } from "./settings-integrations"
import { ParallelJobs } from "./settings-parallel"
import { Choice, Mono, Muted, Seg, TextSetting, Toggle } from "./settings-parts"
import {
  agentPartOf,
  agentPartPath,
  supportedZones,
  timeZones,
  type AgentPart,
  type SettingsTab,
} from "./settings-model"
import { Weather } from "./settings-weather"
import { Network, Notify, PopcanLink, Privacy, Storage } from "./settings-system"
import { Upkeep } from "./settings-upkeep"
import { Trademarks } from "./trademarks"

interface Category extends SettingsSectionItem {
  id: SettingsTab
  keywords: string
  intro?: string
}

const doctorKeys: Readonly<Record<string, MessageKey>> = {
  binder: "settings.panel.doctor.binder",
  "dma-heap": "settings.panel.doctor.dmaHeap",
  "cgroup-v2": "settings.panel.doctor.cgroupV2",
  docker: "settings.panel.doctor.docker",
  memory: "settings.panel.doctor.memory",
  phone: "settings.panel.doctor.phone",
  "nft-tproxy": "settings.panel.doctor.nftTproxy",
}

function doctorName(id: string): string {
  const key = Object.hasOwn(doctorKeys, id) ? doctorKeys[id] : undefined
  return key ? t(key) : id
}

function categories(): Category[] {
  return [
    {
      id: "general",
      label: t("settings.nav.general.label"),
      icon: <SettingsGlyph />,
      keywords: t("settings.nav.general.keywords"),
    },
    {
      id: "appearance",
      label: t("settings.nav.appearance.label"),
      icon: <Wand />,
      keywords: t("settings.nav.appearance.keywords"),
      intro: t("settings.panel.appearance.intro"),
    },
    {
      id: "accessibility",
      label: t("settings.nav.accessibility.label"),
      icon: <AccessibilityGlyph />,
      keywords: t("settings.nav.accessibility.keywords"),
      intro: t("settings.nav.accessibility.intro"),
    },
    {
      id: "voice",
      label: t("settings.nav.voice.label"),
      icon: <Mic />,
      keywords: t("settings.nav.voice.keywords"),
      intro: t("settings.nav.voice.intro"),
    },
    {
      id: "agents",
      label: t("settings.nav.agents.label"),
      icon: <Bot />,
      keywords: t("settings.nav.agents.keywords"),
      intro: t("settings.nav.agents.intro"),
    },
    {
      id: "security",
      label: t("settings.nav.security.label"),
      icon: <Shield />,
      keywords: t("settings.nav.security.keywords"),
    },
    {
      id: "access",
      label: t("settings.nav.access.label"),
      icon: <Plug />,
      keywords: t("settings.nav.access.keywords"),
      intro: t("settings.nav.access.intro"),
    },
    {
      id: "claude",
      label: t("settings.nav.claude.label"),
      icon: <Bot />,
      keywords: t("settings.nav.claude.keywords"),
      intro: t("settings.nav.claude.intro"),
    },
    {
      id: "network",
      label: t("settings.nav.network.label"),
      icon: <Globe />,
      keywords: t("settings.nav.network.keywords"),
    },
    {
      id: "notify",
      label: t("settings.nav.notify.label"),
      icon: <Bell />,
      keywords: t("settings.nav.notify.keywords"),
    },
    {
      id: "link",
      label: t("settings.panel.nav.link.label"),
      icon: <Link />,
      keywords: t("settings.panel.nav.link.keywords"),
    },
    {
      id: "storage",
      label: t("settings.nav.storage.label"),
      icon: <Box />,
      keywords: t("settings.nav.storage.keywords"),
    },
    {
      id: "upkeep",
      label: t("settings.nav.upkeep.label"),
      icon: <Moon />,
      keywords: t("settings.nav.upkeep.keywords"),
    },
    {
      id: "privacy",
      label: t("settings.nav.privacy.label"),
      icon: <Eye />,
      keywords: t("settings.nav.privacy.keywords"),
    },
    {
      id: "integrations",
      label: t("settings.nav.integrations.label"),
      icon: <Webhook />,
      keywords: t("settings.nav.integrations.keywords"),
    },
    {
      id: "danger",
      label: t("settings.nav.danger.label"),
      icon: <TriangleAlert />,
      iconTone: "danger",
      keywords: t("settings.nav.danger.keywords"),
    },
    { id: "about", label: t("settings.nav.about.label"), icon: <Box />, keywords: t("settings.nav.about.keywords") },
  ]
}

function General({ s }: { s: Settings }) {
  const zones = useMemo(() => supportedZones(), [])
  const zone = s.get("server.timeZone")
  const shell = useShellStatus()
  const panel = (k: string) => (v: string) => void attempt(() => s.put(k, v).then(shell.reload))
  return (
    <>
      <SettingsGroup title={t("settings.general.server.title")}>
        <SettingsRow label={t("settings.general.name.label")} description={t("settings.general.name.description")}>
          <TextSetting s={s} k="server.name" label={t("settings.general.name.aria")} />
        </SettingsRow>
        <SettingsRow label={t("settings.general.owner.label")} description={t("settings.general.owner.description")}>
          <TextSetting s={s} k="server.ownerName" label={t("settings.general.owner.aria")} />
        </SettingsRow>
        <SettingsRow
          label={t("settings.network.publicAddress.label")}
          description={t("settings.network.publicAddress.description")}
        >
          <TextSetting
            s={s}
            k="server.origin"
            label={t("settings.network.publicAddress.label")}
            placeholder="https://popcan.example.com"
            problem={(v) =>
              panelAddressOk(v, s.get("server.pagesOrigin")) ? undefined : t("settings.network.publicAddress.invalid")
            }
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.general.region.title")}>
        <SettingsRow
          label={t("settings.general.language.label")}
          description={t("settings.panel.general.languageNote")}
        >
          <Choice
            s={s}
            k="panel.language"
            label={t("settings.general.language.label")}
            options={(s.def("panel.language")?.options ?? ["en"]).map((l) => [l, languageName(l)] as const)}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.general.timeZone.label")}
          description={t("settings.general.timeZone.description")}
        >
          <Choice
            s={s}
            k="server.timeZone"
            label={t("settings.general.timeZone.label")}
            options={[
              ["", t("settings.panel.general.serverZone")] as const,
              ...timeZones(zone, zones).map((z) => [z, z] as const),
            ]}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.general.weekStart.label")}>
          <Seg
            s={s}
            k="panel.weekStart"
            label={t("settings.general.weekStart.label")}
            options={[
              ["mon", t("settings.general.weekStart.monday")],
              ["sun", t("settings.general.weekStart.sunday")],
            ]}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.general.timeFormat.label")}>
          <SegmentedControl
            aria-label={t("settings.general.timeFormat.label")}
            value={s.get("panel.timeFormat")}
            onValueChange={(v) => v && panel("panel.timeFormat")(v)}
          >
            <SegmentedControlItem value="24" disabled={!s.ready}>
              {t("settings.general.timeFormat.hours24")}
            </SegmentedControlItem>
            <SegmentedControlItem value="12" disabled={!s.ready}>
              {t("settings.general.timeFormat.hours12")}
            </SegmentedControlItem>
          </SegmentedControl>
        </SettingsRow>
      </SettingsGroup>
      <Weather s={s} />
      <SettingsGroup title={t("settings.general.behaviour.title")}>
        <SettingsRow label={t("settings.general.openOn.label")}>
          <Choice
            s={s}
            k="panel.openOn"
            label={t("settings.general.openOn.label")}
            onChange={panel("panel.openOn")}
            options={[
              ["overview", t("settings.general.openOn.overview")],
              ["phone", t("settings.general.openOn.phone")],
              ["inbox", t("settings.general.openOn.inbox")],
              ["last", t("settings.general.openOn.lastPage")],
            ]}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.general.shortcuts.label")}
          description={t("settings.general.shortcuts.description")}
        >
          <Toggle
            s={s}
            k="panel.shortcuts"
            label={t("settings.general.shortcuts.label")}
            onChange={panel("panel.shortcuts")}
          />
        </SettingsRow>
      </SettingsGroup>
      <ParallelJobs s={s} />
    </>
  )
}

function languageName(code: string): string {
  try {
    return new Intl.DisplayNames([code], { type: "language" }).of(code) ?? code
  } catch {
    return code
  }
}

const px = (value: number) => t("settings.appearance.unit.px", { value })

function Appearance({ s }: { s: Settings }) {
  const shell = useShellStatus()
  const setting = s.get("appearance.look") || "system"
  const dark = window.matchMedia("(prefers-color-scheme: dark)").matches
  const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches
  const stored = Number(s.get("appearance.blur"))
  const [blur, setBlur] = useState<number | null>(null)
  const shown = blur ?? (Number.isFinite(stored) && s.get("appearance.blur") !== "" ? stored : DEFAULT_BLUR)
  const save = (k: string, v: string) => attempt(() => s.put(k, v).then(shell.reload))
  const set = async (v: string) => {
    syncLook(v)
    if (!(await save("appearance.look", v))) syncLook(setting)
  }
  const glass = s.get("appearance.glass") !== "false"
  return (
    <>
      <SettingsGroup title={t("settings.appearance.look.title")}>
        <AppearancePanel
          {...kitProps.appearancePanel}
          className="p-3"
          look={resolveLook(setting, dark)}
          onLookChange={(next: LookId) => void set(next)}
          followSystem={setting === "system"}
          onFollowSystemChange={(on) => void set(on ? "system" : resolveLook("system", dark))}
          followSystemLabel={t("settings.appearance.followSystem.label")}
          followSystemDescription={t("settings.appearance.followSystem.description")}
          lookLabel={null}
          looksLabel={t("settings.appearance.look.label")}
          disabled={!s.ready}
        />
      </SettingsGroup>
      <SettingsGroup title={t("settings.appearance.glass.title")}>
        <SettingsRow
          label={t("settings.appearance.frosted.label")}
          description={t("settings.appearance.frosted.description")}
        >
          <Toggle
            s={s}
            k="appearance.glass"
            label={t("settings.appearance.frosted.label")}
            onChange={(v) => void save("appearance.glass", v)}
          />
        </SettingsRow>
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 px-3 py-2">
          <span className="min-w-0 truncate text-sm leading-snug font-medium">{t("settings.appearance.blur")}</span>
          <output aria-hidden className="text-xs text-muted-foreground tabular-nums">
            {px(shown)}
          </output>
          <Slider
            aria-label={t("settings.appearance.blur")}
            className="col-span-full"
            min={0}
            max={40}
            step={1}
            value={[shown]}
            disabled={!s.ready || !glass}
            onValueChange={([next]) => setBlur(next ?? DEFAULT_BLUR)}
            onValueCommit={([next]) =>
              void save("appearance.blur", String(next ?? DEFAULT_BLUR)).then(() => setBlur(null))
            }
            valueText={px}
          />
        </div>
      </SettingsGroup>
      <SettingsGroup title={t("settings.appearance.motion.title")}>
        <SettingsRow
          label={t("settings.appearance.reducedMotion.label")}
          description={t("settings.appearance.reducedMotion.description")}
        >
          <Muted>{reduced ? t("settings.panel.appearance.on") : t("settings.appearance.reducedMotion.value")}</Muted>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.appearance.layout.title")}>
        <SettingsRow
          label={t("settings.appearance.sidebarWidth.label")}
          description={t("settings.appearance.sidebarWidth.description")}
        >
          <span className="text-sm tabular-nums">
            {t("settings.appearance.sidebarWidth.value", { width: sidebarWidth(shell.data?.prefs) })}
          </span>
        </SettingsRow>
      </SettingsGroup>
      <div className="flex min-w-0 flex-wrap gap-2">
        <Button
          size="sm"
          disabled={!s.ready}
          onClick={() =>
            void attempt(async () => {
              await Promise.all(APPEARANCE_KEYS.map((k) => s.reset(k)))
              syncLook("system")
              shell.reload()
            })
          }
        >
          {t("settings.appearance.reset")}
        </Button>
      </div>
    </>
  )
}

function Danger() {
  const [open, setOpen] = useState(false)
  const [word, setWord] = useState("")
  const tunnel = useQuery("tunnel", () => tunnelGet()).data?.panel || undefined
  return (
    <>
      <SettingsGroup title={t("settings.danger.export.title")}>
        <SettingsRow
          label={t("settings.danger.export.label")}
          description={t("settings.panel.danger.export.description")}
        >
          <Button
            size="sm"
            onClick={() => void attempt(() => download("/api/v1/system/export", "popcan-export.tar.gz"))}
          >
            <Download aria-hidden />
            {t("settings.danger.export.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.danger.zone.title")} tone="danger">
        <SettingsRow label={t("settings.danger.memory.label")} description={t("settings.danger.memory.description")}>
          <InlineConfirm
            {...kitProps.inlineConfirm}
            label={t("settings.danger.memory.button")}
            question={t("settings.danger.memory.question")}
            confirmLabel={t("settings.danger.memory.button")}
            onConfirm={() => void attempt(() => agentForget().then(() => undefined))}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.danger.reset.label")}
          description={t("settings.panel.danger.reset.description")}
        >
          <Button size="sm" variant="danger" onClick={() => setOpen(true)}>
            {t("settings.danger.reset.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent {...kitProps.dialogContent} title={t("settings.danger.reset.label")}>
          <p className="text-sm text-muted-foreground">{t("settings.panel.danger.reset.warning")}</p>
          {tunnel && (
            <div className="grid justify-items-start gap-2">
              <p role="status" className="text-sm text-danger">
                {t("settings.panel.danger.reset.tunnel", { panel: tunnel })}
              </p>
              <Button size="sm" onClick={() => navigate("/settings/network")}>
                {t("settings.panel.danger.reset.tunnelOpen")}
              </Button>
            </div>
          )}
          <Field label={t("settings.panel.danger.reset.type")}>
            <Input value={word} onChange={(e) => setWord(e.currentTarget.value)} autoComplete="off" />
          </Field>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setOpen(false)}>{t("common.action.cancel")}</Button>
            <Button
              variant="danger"
              disabled={word !== "reset" || tunnel !== undefined}
              onClick={() =>
                void attempt(async () => {
                  await systemReset({ confirm: word })
                  window.location.assign("/")
                })
              }
            >
              {t("settings.danger.reset.label")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}

function About() {
  const about = useQuery("settings-about", () => systemAbout())
  const doctor = useQuery("settings-doctor", () => systemDoctor())
  const [licences, setLicences] = useState(false)
  const a = about.data
  return (
    <>
      <Panel padding="lg" className="justify-items-center gap-0.5 p-5.5 text-center">
        <IconTile icon={<Box />} tone="brand" variant="solid" size="xl" className="mb-1.5" />
        <b className="text-base font-semibold">popcan</b>
        <span className="text-sm text-muted-foreground tabular-nums">{a?.version ?? "—"}</span>
        <span className="text-sm text-muted-foreground">{t("settings.about.tagline")}</span>
      </Panel>
      <SettingsGroup title={t("settings.about.details.title")}>
        <SettingsRow label={t("settings.panel.about.runtime")}>
          <Mono>{a ? `${a.go} · ${a.os}/${a.arch}` : ""}</Mono>
        </SettingsRow>
        <SettingsRow label={t("settings.panel.about.started")}>
          <span className="text-sm tabular-nums">{a ? dateTime(a.started) : ""}</span>
        </SettingsRow>
        <SettingsRow label={t("settings.panel.about.schema")}>
          <span className="text-sm tabular-nums">{a?.migration ?? ""}</span>
        </SettingsRow>
        <SettingsRow label={t("settings.about.licences.label")} description={t("settings.about.licences.description")}>
          <Button size="sm" onClick={() => setLicences(true)}>
            {t("settings.about.licences.button")}
          </Button>
        </SettingsRow>
        <SettingsRow label={t("settings.about.support.label")}>
          <Button size="sm" onClick={() => navigate("/support")}>
            {t("settings.about.support.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.panel.about.doctor.title")}>
        {(doctor.data ?? []).map((c) => (
          <SettingsRow
            key={c.id}
            icon={<Stethoscope />}
            iconTone={c.status === "ok" ? "ok" : c.status === "warn" ? "warn" : "danger"}
            label={doctorName(c.id)}
            description={c.detail}
          >
            <Tag size="sm" tone={c.status === "ok" ? "ok" : c.status === "warn" ? "warn" : "danger"}>
              {t(`settings.panel.doctor.status.${c.status}`)}
            </Tag>
          </SettingsRow>
        ))}
        {doctor.data?.length === 0 ? <SettingsRow label={t("settings.panel.about.doctor.none")} /> : null}
      </SettingsGroup>
      <Licences open={licences} onOpenChange={setLicences} />
    </>
  )
}

function Licences({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("settings.about.licences.label")}>
        {open ? <LicenceList /> : null}
      </DialogContent>
    </Dialog>
  )
}

function LicenceList() {
  const q = useQuery("settings-licences", () => systemLicences())
  return (
    <>
      <p className="text-sm text-muted-foreground">
        {t("settings.panel.about.licence", { license: q.data?.license ?? "" })}
      </p>
      <ul className="grid max-h-80 min-w-0 gap-1 overflow-y-auto text-xs">
        {(q.data?.modules ?? []).map((m) => (
          <li key={m.path} className="flex min-w-0 justify-between gap-3">
            <Mono>{m.path}</Mono>
            <span className="shrink-0 text-muted-foreground tabular-nums">{m.version}</span>
          </li>
        ))}
      </ul>
      <Trademarks />
    </>
  )
}

/** A part of a section takes the focus when it opens; a press in the list of sections keeps it there. */
function useHeadingFocus(section: SettingsTab | undefined, part: AgentPart | undefined) {
  const root = useRef<HTMLDivElement>(null)
  const before = useRef({ section, part })
  useEffect(() => {
    const last = before.current
    before.current = { section, part }
    if (last.section !== section || last.part === part) return
    const heading = root.current?.querySelector<HTMLElement>('[data-slot="settings-layout-content"] h2')
    if (!heading) return
    heading.tabIndex = -1
    heading.focus()
  }, [section, part])
  return root
}

function Body({ id, part, s, now }: { id: SettingsTab; part: AgentPart | undefined; s: Settings; now: number }) {
  switch (id) {
    case "general":
      return <General s={s} />
    case "appearance":
      return <Appearance s={s} />
    case "accessibility":
      return <Accessibility s={s} />
    case "voice":
      return <Voice s={s} />
    case "agents":
      return <AgentSettings key={part} part={part} />
    case "security":
      return <Security s={s} now={now} />
    case "access":
      return <Access s={s} now={now} />
    case "claude":
      return <ConnectClaude s={s} />
    case "network":
      return <Network s={s} />
    case "notify":
      return <Notify s={s} />
    case "link":
      return <PopcanLink s={s} />
    case "storage":
      return <Storage s={s} />
    case "upkeep":
      return <Upkeep s={s} />
    case "privacy":
      return <Privacy s={s} />
    case "integrations":
      return <Integrations />
    case "danger":
      return <Danger />
    default:
      return <About />
  }
}

function matches(c: Category, query: string) {
  const needle = query.trim().toLowerCase()
  return !needle || `${c.label} ${c.keywords}`.toLowerCase().includes(needle)
}

export default function Page({ match }: RouteProps) {
  const now = useNow(60_000)
  const s = useSettings()
  const [query, setQuery] = useState("")
  const all = useMemo(() => categories(), [])
  const visible = all.filter((c) => matches(c, query))
  const asked = agentPartOf(match.params.part)
  const tab = match.params.part === undefined ? (match.params.tab ?? "general") : "agents"
  const current = visible.find((c) => c.id === tab) ?? visible[0]
  const part = current?.id === "agents" ? asked : undefined
  const root = useHeadingFocus(current?.id, part)
  const links = [
    { id: "/backups", label: t("settings.links.backups"), icon: <HardDriveDownload /> },
    { id: "/phone/new-apps", label: t("apps.phone.newApps.title"), icon: <Smartphone /> },
    { id: "/stash", label: t("settings.links.vault"), icon: <KeyRound /> },
  ]
  return (
    <PageShell
      section="settings"
      status={t("settings.page.status", { count: all.length })}
      onBack={part && (() => navigate(agentPartPath()))}
      backLabel={t("agentp.part.back")}
    >
      <SettingsLayout
        ref={root}
        title={part && agentPartLabel(part)}
        {...kitProps.settingsLayout}
        className="h-full"
        sections={visible}
        value={current?.id ?? ""}
        onValueChange={(id) => navigate(`/settings/${id}`)}
        search={
          <Input
            aria-label={t("settings.search.label")}
            placeholder={t("settings.search.label")}
            type="search"
            variant="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            start={<Search aria-hidden />}
          />
        }
        emptyNav={t("settings.nav.empty")}
        description={part ? undefined : current?.intro}
        links={links}
        linksLabel={t("settings.links.label")}
        onLinkClick={navigate}
      >
        {s.error && !s.ready ? <LoadError {...kitProps.loadError} onRetry={s.reload} /> : null}
        {current ? (
          <Body id={current.id} part={part} s={s} now={now} />
        ) : (
          <p className="text-sm text-muted-foreground">{t("settings.nav.emptyBody", { query })}</p>
        )}
      </SettingsLayout>
    </PageShell>
  )
}
