import {
  Button,
  ConsentCheck,
  Dialog,
  DialogContent,
  Field,
  Input,
  RadioGroup,
  RadioGroupItem,
  SettingsSelect,
  Switch,
} from "@popcan/ui"
import { Collapse } from "@popcan/ui/motion"
import { useState } from "react"
import { agentConnections, modelRoleSet, settingsPut, type CallNotice, type ModelRole } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { shortDate } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { connectionsFor, modelNameOk } from "../agent-model"
import { phraseOf } from "../calls/calls-model"
import { settingsPath } from "../settings/map"
import { Quiet, Row, Rows, Section, soft, wideSelect, Wrong, type Settings, touch } from "./bits"
import { connectionHost, listeningOf, type Listening } from "./numbers-model"

const toModels = () => navigate(settingsPath("agents/models"))

export function listeningSays(l: Listening): string {
  if (l.trouble) return t("numbers.listening.says.stopped")
  if (l.who === "key") return t("numbers.listening.says.key", { model: l.model })
  return l.who === "home" ? t("numbers.listening.says.home") : t("numbers.listening.says.off")
}

export function ListeningSection({
  settings,
  role,
  hideTitle,
  onAsk,
  onChanged,
}: {
  settings: Settings
  role: ModelRole | undefined
  hideTitle: boolean
  onAsk: () => void
  onChanged: () => void
}) {
  const now = listeningOf(settings.value("calls.transcribe"), role)
  const [wanted, setWanted] = useState(false)
  const since = settings.changed("calls.transcribe")
  const none = wanted && now.who === "off"
  const works = role !== undefined && now.who !== "off" && !now.trouble
  const choose = (next: string) => {
    if (next === "key") return onAsk()
    if (next === "home" && !(role?.local && !role.problem)) return setWanted(true)
    setWanted(false)
    void attempt(async () => {
      if (next === "off") await settingsPut({ key: "calls.captions" }, { value: "false" })
      await settingsPut({ key: "calls.transcribe" }, { value: next === "home" ? "local" : "off" })
      onChanged()
    })
  }
  const trouble = none ? "none" : now.trouble
  return (
    <Section
      part="listening"
      title={t("numbers.listening.title")}
      lead={t("numbers.listening.lead")}
      hideTitle={hideTitle}
    >
      <div className="grid min-w-0">
        <RadioGroup
          aria-label={t("numbers.listening.title")}
          className="gap-4 border-y border-border py-4 max-md:gap-5"
          value={none ? "home" : now.who}
          onValueChange={choose}
        >
          {(["off", "home", "key"] as const).map((who) => (
            <RadioGroupItem
              key={who}
              value={who}
              label={t(`numbers.listening.who.${who}.label`)}
              description={t(`numbers.listening.who.${who}.about`)}
            />
          ))}
        </RadioGroup>
        {trouble && (
          <div className="grid justify-items-start gap-3 border-b border-border py-4">
            <Wrong tone="warn">
              {trouble === "moved"
                ? t("numbers.listening.moved")
                : now.who === "key"
                  ? t("numbers.consent.none")
                  : t("numbers.listening.none")}
            </Wrong>
            <Button {...soft} onClick={toModels}>
              {t("numbers.consent.addModel")}
            </Button>
          </div>
        )}
        <Collapse open={works}>
          <Rows className="border-t-0">
            <Row
              label={t("numbers.consent.model")}
              description={t(now.who === "key" ? "numbers.listening.away" : "numbers.listening.home", {
                model: now.model,
                address: now.host,
              })}
            >
              <Button
                {...soft}
                aria-label={t("numbers.listening.changeModel")}
                onClick={now.who === "key" ? onAsk : toModels}
              >
                {t("numbers.phrase.change")}
              </Button>
            </Row>
            {since && (
              <Quiet className="py-3 text-xs">{t("numbers.listening.since", { date: shortDate(since) })}</Quiet>
            )}
            <Row
              label={t("numbers.listening.captions.label")}
              description={
                now.who === "key"
                  ? t("numbers.listening.captions.away", { address: now.host })
                  : t("numbers.listening.captions.home")
              }
            >
              <Switch
                aria-label={t("numbers.listening.captions.label")}
                checked={settings.value("calls.captions") === "true"}
                onCheckedChange={(on) => void settings.put("calls.captions", String(on))}
              />
            </Row>
          </Rows>
          <Quiet className="pt-3 text-xs">{t("numbers.listening.counts")}</Quiet>
        </Collapse>
      </div>
    </Section>
  )
}

/** Asks before the sound of calls leaves for a company, and sets the model that gets it. */
export function ConsentDialog({
  role,
  notice,
  onClose,
  onChanged,
}: {
  role: ModelRole | undefined
  notice: CallNotice | undefined
  onClose: () => void
  onChanged: () => void
}) {
  const q = useQuery("numbers:connections", () => agentConnections())
  const list = q.data && connectionsFor("stt", q.data).filter((c) => c.kind === "model" && !c.local)
  const [picked, setPicked] = useState<string>()
  const [typed, setTyped] = useState<string>()
  const [agreed, setAgreed] = useState(false)
  const [busy, setBusy] = useState(false)
  const chosen = list?.find((c) => c.id === (picked ?? role?.connection)) ?? list?.[0]
  const same = chosen !== undefined && chosen.id === role?.connection
  const model = typed ?? (same ? (role?.model ?? "") : "")
  const name = chosen?.name ?? ""
  const host = (chosen && connectionHost(chosen)) || (same ? role?.address : "") || name
  const agree = () => {
    if (!chosen) return
    setBusy(true)
    void attempt(async () => {
      await modelRoleSet({ role: "stt" }, { connection: chosen.id, model: model.trim() || undefined })
      await settingsPut({ key: "calls.transcribe" }, { value: "any" })
      onChanged()
      onClose()
    }).finally(() => setBusy(false))
  }
  const phrase = notice ? phraseOf(notice.phrases, notice.language, "any") : ""
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        title={t("numbers.consent.title")}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            {list?.length === 0 ? (
              <Button variant="neutral" onClick={toModels}>
                {t("numbers.consent.addModel")}
              </Button>
            ) : (
              <Button
                variant="neutral"
                disabled={!agreed || !chosen || !modelNameOk(model)}
                loading={busy}
                onClick={agree}
              >
                {t("numbers.consent.action")}
              </Button>
            )}
          </>
        }
      >
        {list?.length === 0 && <p className="pt-2 leading-normal">{t("numbers.consent.none")}</p>}
        {chosen && (
          <div className="grid gap-4 pt-2 leading-normal">
            <Field label={t("numbers.consent.model")} description={t("numbers.consent.modelAbout")}>
              <SettingsSelect
                label={t("numbers.consent.model")}
                className={wideSelect}
                value={chosen.id}
                onValueChange={(next) => {
                  setPicked(next)
                  setTyped(undefined)
                  setAgreed(false)
                }}
                options={(list ?? []).map((c) => ({ value: c.id, label: c.name }))}
              />
            </Field>
            <Field
              label={t("numbers.consent.name")}
              description={chosen.model ? t("numbers.consent.nameAbout", { model: chosen.model }) : undefined}
            >
              <Input
                dir="ltr"
                maxLength={128}
                autoCapitalize="none"
                spellCheck={false}
                aria-invalid={!modelNameOk(model) || undefined}
                value={model}
                onChange={(e) => {
                  setTyped(e.target.value)
                  setAgreed(false)
                }}
              />
            </Field>
            <p className="[overflow-wrap:anywhere]">{t("numbers.consent.goes", { address: host })}</p>
            <p>{t("numbers.consent.captions")}</p>
            {notice && notice.scope !== "off" && phrase && <p>{t("numbers.consent.phrase", { phrase })}</p>}
            <ConsentCheck className="border-t border-border pt-4" checked={agreed} onCheckedChange={setAgreed}>
              {t("numbers.consent.accept", { model: name })}
            </ConsentCheck>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}
