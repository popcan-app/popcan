import { cn, Field, Input } from "@popcan/ui"
import { Check, X } from "lucide-react"
import type { Fit } from "../../api/api.gen"
import { bigField, bigInput, ServerCommand, Secret } from "../../auth/frame"
import { t } from "../../i18n"
import type { Profile } from "../../lib/a11y-profiles"
import type { Topic } from "./dialog"
import type { Draft, Service } from "./draft"
import { gib, HOST_COMMAND, isListed } from "./model"
import { Answer, Group, Note, Read, Rows, SwitchLine } from "./parts"

export interface StepProps {
  d: Draft
  set: (change: Partial<Draft>) => void
  open: (topic: Topic) => void
}

const size = (mib: number) => (mib > 0 ? gib(mib) : "")

function CheckLine({ ok, title, text }: { ok: boolean; title: string; text: string }) {
  const Icon = ok ? Check : X
  return (
    <li className="flex items-start gap-3 py-3">
      <span
        aria-hidden
        className={cn(
          "mt-0.5 grid size-5 shrink-0 place-items-center rounded-full text-background",
          ok ? "bg-ok" : "bg-danger",
        )}
      >
        <Icon className="size-3.5" strokeWidth={3} />
      </span>
      <span className="grid min-w-0 gap-0.5">
        <span className="text-title font-medium">
          <span className="sr-only">{t(ok ? "setup.welcome.fine" : "setup.welcome.lacks")} </span>
          {title}
        </span>
        {text ? <span className="text-base text-muted-foreground">{text}</span> : null}
      </span>
    </li>
  )
}

export function Welcome({ fit }: { fit: Fit }) {
  if (fit.ok)
    return (
      <p role="status" className="flex items-center gap-3 text-base">
        <span
          aria-hidden
          className="grid size-6 shrink-0 place-items-center rounded-full bg-ok text-background transition-transform motion-reduce:transition-none starting:scale-0"
        >
          <Check className="size-4" strokeWidth={3} />
        </span>
        <span>
          <span className="font-medium">{t("setup.welcome.fits")}</span>{" "}
          {fit.memoryMiB > 0 && fit.freeMiB > 0 ? (
            <span className="text-muted-foreground">
              {t("setup.welcome.facts", { cores: fit.cores, memory: gib(fit.memoryMiB), free: gib(fit.freeMiB) })}
            </span>
          ) : null}
        </span>
      </p>
    )
  return (
    <>
      <ul className="grid divide-y divide-border border-y border-border">
        <CheckLine
          ok={fit.android}
          title={t("setup.welcome.android")}
          text={t(fit.android ? "setup.welcome.androidOk" : "setup.welcome.androidBad")}
        />
        <CheckLine
          ok={fit.engine}
          title={t("setup.welcome.engine")}
          text={t(fit.engine ? "setup.welcome.engineOk" : "setup.welcome.engineBad")}
        />
        <CheckLine
          ok={fit.memory}
          title={t("setup.welcome.memory")}
          text={size(fit.memoryMiB) || t("setup.welcome.memoryUnknown")}
        />
        <CheckLine
          ok={fit.disk}
          title={t("setup.welcome.disk")}
          text={fit.freeMiB > 0 ? t("setup.welcome.diskText", { free: gib(fit.freeMiB) }) : ""}
        />
      </ul>
      {fit.android ? null : <ServerCommand>{HOST_COMMAND}</ServerCommand>}
    </>
  )
}

export function You({ d, set, error }: Omit<StepProps, "open"> & { error?: string }) {
  return (
    <div className="grid gap-6">
      <Field
        label={
          <>
            {t("setup.you.name")} <span className="font-normal text-muted-foreground">{t("setup.you.optional")}</span>
          </>
        }
        className={bigField}
      >
        <Input
          name="name"
          autoComplete="name"
          maxLength={80}
          value={d.name}
          onChange={(e) => set({ name: e.target.value })}
          className={bigInput}
        />
      </Field>
      <Secret
        label={t("auth.field.password")}
        value={d.password}
        onChange={(password) => set({ password })}
        autoComplete="new-password"
        hint={t("auth.fresh.hint")}
        error={error}
      />
    </div>
  )
}

const PROFILE_ORDER: readonly Profile[] = ["largeText", "screenReader", "switch", "voice"]

export function Access({ d, set, readingOff }: Omit<StepProps, "open"> & { readingOff: boolean }) {
  const listed = isListed(d.profiles)
  const reading = listed ? "visible" : readingOff ? "off" : "hidden"
  const toggle = (id: Profile, on: boolean) =>
    set({
      profiles: on ? [...d.profiles, id] : d.profiles.filter((p) => p !== id),
      own: Object.fromEntries(Object.entries(d.own).filter(([, chosen]) => chosen)),
      accessTouched: true,
    })
  return (
    <>
      <Group label={t("setup.access.legend")} hide>
        {PROFILE_ORDER.map((id) => (
          <Answer
            key={id}
            type="checkbox"
            name="profile"
            title={t(`settings.accessibility.profile.${id}.label`)}
            checked={d.profiles.includes(id)}
            onChange={(on) => toggle(id, on)}
          >
            {t(`setup.access.${id}`)}
          </Answer>
        ))}
      </Group>
      <div role="status" className="grid gap-1 border-t border-border pt-4">
        <p className="text-title font-medium">{t(`setup.access.${reading}`)}</p>
        <Note>
          {t(`setup.access.${reading}Text`)}
          {d.profiles.includes("voice") ? ` ${t("setup.access.voiceNote")}` : ""}
        </Note>
      </div>
    </>
  )
}

export function Services({ d, set, open, agreed }: StepProps & { agreed: (service: Service) => boolean }) {
  const line = (service: Service, name: string, text: string) => {
    const action = t(agreed(service) ? "setup.services.agreed" : "setup.services.read")
    return (
      <SwitchLine
        title={name}
        text={text}
        checked={d.services[service]}
        onChange={(on) => set({ services: { ...d.services, [service]: on } })}
        action={
          d.services[service] ? (
            <Read label={t("setup.services.about", { action, name })} onClick={() => open(service)}>
              {action}
            </Read>
          ) : null
        }
      />
    )
  }
  return (
    <>
      <Rows>
        {line("microg", t("agreements.service.google"), t("setup.services.googleText"))}
        {line("store", t("agreements.service.store"), t("setup.services.storeText"))}
      </Rows>
      <div className="grid justify-items-start">
        <Note>{t("setup.services.note")}</Note>
        <Read onClick={() => open("limits")}>{t("setup.services.limits")}</Read>
      </div>
    </>
  )
}
