import { useMemo, useState } from "react"
import { agentForget, gitAccess, linkStatus, systemAbout, systemLicences, webhooksList } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { download } from "../../lib/download"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { CaptureDevices } from "../internet/capture-devices"
import { ServerAppsFlip } from "../server-apps/switch"
import type { BodyProps } from "./body"
import { useHead } from "./head"
import { Act, Ask, Dlg, Group, OpenRow, PageRow, Quiet, Row, SettingFlip } from "./quiet"
import { Trademarks } from "./trademarks"

function Licences({ onClose }: { onClose: () => void }) {
  const q = useQuery("settings-licences", () => systemLicences())
  return (
    <Dlg onClose={onClose} title={t("settings.about.licences.label")}>
      <Loaded q={q}>
        {({ license, modules }) => (
          <>
            <Quiet>{t("settings.panel.about.licence", { license })}</Quiet>
            <ul
              aria-label={t("settings.about.licences.parts")}
              // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex
              tabIndex={0}
              className="grid max-h-80 min-w-0 gap-1.5 overflow-y-auto text-xs"
            >
              {modules.map((m) => (
                <li key={m.path} className="flex min-w-0 justify-between gap-3">
                  <bdi dir="ltr" className="min-w-0 font-mono [overflow-wrap:anywhere]">
                    {m.path}
                  </bdi>
                  <span className="shrink-0 text-muted-foreground tabular-nums">{m.version}</span>
                </li>
              ))}
            </ul>
          </>
        )}
      </Loaded>
      <Trademarks />
    </Dlg>
  )
}

function Memory() {
  const [asking, setAsking] = useState(false)
  const [forgot, setForgot] = useState(false)
  return (
    <Row label={t("settings.danger.memory.label")} hint={t("settings.danger.memory.description")}>
      {forgot ? (
        <span role="status" className="text-sm text-muted-foreground">
          {t("settings.danger.memory.done")}
        </span>
      ) : (
        <Act variant="danger-ghost" onClick={() => setAsking(true)}>
          {t("settings.danger.memory.button")}
        </Act>
      )}
      <Ask
        open={asking}
        onClose={() => setAsking(false)}
        title={t("settings.danger.memory.question")}
        description={t("settings.danger.memory.explain")}
        confirm={t("settings.danger.memory.button")}
        onConfirm={() => {
          setAsking(false)
          void attempt(() => agentForget().then(() => setForgot(true)))
        }}
      />
    </Row>
  )
}

export function Advanced({ s }: BodyProps) {
  useHead(useMemo(() => ({ description: t("settings.advanced.intro") }), []))
  const link = useQuery("link-status-settings", () => linkStatus()).data
  const hooks = useQuery("settings-webhooks", () => webhooksList()).data
  const git = useQuery("git-access", () => gitAccess()).data
  const about = useQuery("settings-about", () => systemAbout()).data
  const [licences, setLicences] = useState(false)
  return (
    <>
      <Group title={t("settings.advanced.connections")}>
        <PageRow
          page="advanced/popcan"
          value={
            link && (!link.enabled ? t("common.state.off") : link.identity ? link.shortId : t("linkid.row.none.label"))
          }
        />
        <PageRow page="advanced/webhooks" value={hooks && String(hooks.length)} />
        <PageRow page="advanced/git" value={git && t(git.enabled ? "common.state.on" : "common.state.off")} />
        <SettingFlip
          s={s}
          k="network.mitm"
          label={t("settings.network.capture.label")}
          hint={t("settings.network.capture.description")}
        />
        {s.get("network.mitm") === "true" && <CaptureDevices />}
        <PageRow page="agents/models" label={t("settings.advanced.models")} hint={t("settings.advanced.underAgents")} />
        <PageRow page="agents/rules" hint={t("settings.advanced.underAgents")} />
        <OpenRow
          label={t("settings.network.routing.label")}
          hint={t("settings.panel.network.routing")}
          href="/internet"
        />
        <OpenRow label={t("apps.phone.newApps.title")} hint={t("settings.advanced.newApps")} href="/phone/new-apps" />
        <ServerAppsFlip s={s} />
      </Group>
      <Group title={t("settings.advanced.data")}>
        <PageRow page="advanced/activity" />
        <Row label={t("settings.danger.export.label")} hint={t("settings.panel.danger.export.description")}>
          <Act onClick={() => void attempt(() => download("/api/v1/system/export", "popcan-export.tar.gz"))}>
            {t("common.action.download")}
          </Act>
        </Row>
        <Memory />
        <PageRow
          page="system/storage"
          label={t("settings.danger.reset.label")}
          hint={t("settings.advanced.eraseHint")}
        />
      </Group>
      <Group title={t("settings.advanced.about")} description={t("settings.about.tagline")}>
        <Row
          label={about ? t("settings.advanced.version", { version: about.version }) : t("settings.system.popcan")}
          hint={
            about &&
            t("settings.advanced.build", {
              schema: String(about.migration),
              os: about.os,
              arch: about.arch,
              go: about.go,
            })
          }
        />
        <OpenRow label={t("settings.about.licences.label")} onOpen={() => setLicences(true)} />
        <OpenRow label={t("settings.about.support.label")} href="/support" />
      </Group>
      {licences && <Licences onClose={() => setLicences(false)} />}
    </>
  )
}
