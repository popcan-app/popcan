import { MoreMenu } from "@popcan/ui"
import { useMemo, useRef, useState, type ChangeEvent } from "react"
import {
  a11yFixDelete,
  a11yFixes,
  a11yFixesDelete,
  a11yFixesExport,
  a11yFixesImport,
  a11yGuessesForget,
  a11yStatus,
  type A11yBundle,
  type A11yFix,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt, ErrorLine } from "../../lib/act"
import { announce } from "../../lib/announcer"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { byApp, FIX_ROLES, roleKey, targetName } from "../repair-model"
import type { BodyProps } from "./body"
import { useHead } from "./head"
import { Act, Ask, Group, NoRows, Row, SettingFlip } from "./quiet"
import { SideRow } from "./voice"

function fixText(f: A11yFix): string {
  const target = targetName(f.target ?? "")
  switch (f.kind) {
    case "rename":
      return t("settings.accessibility.fixes.rename", { target, name: f.name ?? "" })
    case "hide":
      return t("settings.accessibility.fixes.hide", { target })
    case "role": {
      const role = FIX_ROLES.find((r) => r === f.role)
      return t("settings.accessibility.fixes.role", { target, role: role ? t(roleKey(role)) : (f.role ?? "") })
    }
    case "group":
      return t("settings.accessibility.fixes.group", { count: f.targets?.length ?? 0, name: f.name ?? "" })
  }
  if (f.gesture)
    return t("settings.accessibility.fixes.gesture", {
      phrase: f.phrase ?? "",
      gesture: t(`settings.accessibility.fixes.gestureOf.${f.gesture.kind}`),
    })
  return t("settings.accessibility.fixes.command", { phrase: f.phrase ?? "", target })
}

function download(bundle: A11yBundle) {
  const url = URL.createObjectURL(new Blob([JSON.stringify(bundle, null, 2)], { type: "application/json" }))
  const a = document.createElement("a")
  a.href = url
  a.download = `${bundle.package}.a11y-fixes.json`
  a.click()
  URL.revokeObjectURL(url)
}

function Fixes() {
  const q = useQuery("a11y-fixes", () => a11yFixes())
  const file = useRef<HTMLInputElement>(null)
  const [error, setError] = useState<string>()
  const [asked, setAsked] = useState<string>()
  const run = (go: () => Promise<unknown>) => void attempt(() => go().then(q.reload))
  const importFile = (e: ChangeEvent<HTMLInputElement>) => {
    const f = e.currentTarget.files?.[0]
    e.currentTarget.value = ""
    if (!f) return
    setError(undefined)
    f.text()
      .then((text) => a11yFixesImport(JSON.parse(text) as A11yBundle))
      .then((r) => {
        announce(t("settings.accessibility.fixes.imported", { count: r.added }))
        q.reload()
      })
      .catch(() => setError(t("settings.accessibility.fixes.importFailed")))
  }
  return (
    <div className="grid min-w-0 gap-3">
      <Group
        title={t("settings.accessibility.fixes.title")}
        description={t("settings.accessibility.fixes.description")}
        action={
          <>
            <input ref={file} type="file" accept="application/json,.json" className="hidden" onChange={importFile} />
            <Act aria-label={t("settings.accessibility.fixes.importLabel")} onClick={() => file.current?.click()}>
              {t("settings.accessibility.fixes.import")}
            </Act>
          </>
        }
      >
        <Loaded q={q}>
          {({ fixes }) => (fixes?.length ? null : <NoRows>{t("settings.accessibility.fixes.empty")}</NoRows>)}
        </Loaded>
      </Group>
      <ErrorLine text={error} />
      {byApp(q.data?.fixes ?? []).map(([pkg, list]) => (
        <Group
          key={pkg}
          headingAs="h4"
          title={<span className="text-sm text-muted-foreground">{pkg}</span>}
          className="gap-1"
          action={
            <MoreMenu
              label={t("settings.accessibility.fixes.more", { app: pkg })}
              className="max-md:size-11"
              items={[
                {
                  id: "export",
                  label: t("settings.accessibility.fixes.export"),
                  onSelect: () => run(() => a11yFixesExport({ package: pkg }).then(download)),
                },
                {
                  id: "delete",
                  label: t("settings.accessibility.fixes.deleteApp"),
                  tone: "danger",
                  onSelect: () => setAsked(pkg),
                },
              ]}
            />
          }
        >
          {list.map((f) => (
            <Row key={f.id} label={fixText(f)}>
              <Act
                variant="danger-ghost"
                aria-label={t("settings.action.deleteOf", { name: fixText(f) })}
                onClick={() => run(() => a11yFixDelete({ id: f.id }))}
              >
                {t("common.action.delete")}
              </Act>
            </Row>
          ))}
        </Group>
      ))}
      <Ask
        open={asked !== undefined}
        onClose={() => setAsked(undefined)}
        title={t("settings.accessibility.fixes.deleteAppQuestion", { app: asked ?? "" })}
        description={t("settings.accessibility.fixes.deleteAppHint")}
        confirm={t("settings.accessibility.fixes.deleteApp")}
        tone="danger"
        onConfirm={() => asked && run(() => a11yFixesDelete({ package: asked }))}
      />
    </div>
  )
}

/** Fixing apps: the models that guess names and read screens, whether screen contents may leave, and the owner's fixes. */
export function Repair({ s }: BodyProps) {
  useHead(useMemo(() => ({ description: t("settings.accessibility.repair.description") }), []))
  const { data: status, reload } = useQuery("a11y-status", () => a11yStatus())
  const [forgotten, setForgotten] = useState(false)
  return (
    <>
      <Group title={t("settings.accessibility.repair.title")}>
        <SettingFlip
          s={s}
          k="a11y.guessLabels"
          label={t("settings.accessibility.guessLabels.label")}
          hint={t("settings.accessibility.guessLabels.description")}
          saved={reload}
        />
        <SettingFlip
          s={s}
          k="a11y.recognize"
          label={t("settings.accessibility.recognize.label")}
          hint={t("settings.accessibility.recognize.description")}
          saved={reload}
        />
        <SettingFlip
          s={s}
          k="a11y.cloud"
          label={t("settings.accessibility.cloud.label")}
          hint={t("settings.accessibility.cloud.description")}
          saved={reload}
        />
        {status && (
          <>
            <SideRow
              side={status.vision}
              label={t("settings.accessibility.models.vision")}
              leaves="settings.accessibility.models.leaves"
            />
            <SideRow
              side={status.fast}
              label={t("settings.accessibility.models.fast")}
              leaves="settings.accessibility.models.leaves"
            />
          </>
        )}
        <Row
          label={t("settings.accessibility.guesses.label")}
          value={forgotten && <span role="status">{t("settings.accessibility.guesses.forgotten")}</span>}
        >
          {!forgotten && (
            <Act onClick={() => void attempt(() => a11yGuessesForget()).then(setForgotten)}>
              {t("settings.accessibility.guesses.forget")}
            </Act>
          )}
        </Row>
      </Group>
      <Fixes />
    </>
  )
}
