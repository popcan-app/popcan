import { PopcanMark } from "@popcan/brand"
import { Button, Dialog, DialogContent } from "@popcan/ui"
import { useEffect, useRef } from "react"
import { createPortal } from "react-dom"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { hostOf, type Place } from "./address-model"
import { Act, footer44, NoOtherWay, OnServer, Outside, Section, Text, Value } from "./bits"

function offText(place: Place, using: boolean): string {
  const port = String(place.port)
  if (!place.url) return t(using ? "settings.address.off.usingPort" : "settings.address.off.openPort", { port })
  if (using) return t("settings.address.off.usingAt", { address: place.url })
  return t(place.kind === "home" ? "settings.address.off.homeAt" : "settings.address.off.openAt", {
    address: place.url,
  })
}

/** Asks before the address from outside changes under the owner, or goes. */
export function MoveDialog({
  from,
  to,
  using,
  busy,
  place,
  onClose,
  onMove,
}: {
  from: string
  /** The new address. Empty when it is turned off. */
  to: string
  using: boolean
  busy: boolean
  place: Place
  onClose: () => void
  onMove: () => void
}) {
  const off = !to
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={footer44}
        title={t(off ? "settings.address.off.title" : "settings.address.move.title")}
        description={t(off ? "settings.address.off.text" : "settings.address.move.text", { from: hostOf(from) })}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button variant={off ? "danger" : "neutral"} loading={busy} onClick={onMove}>
              {t(off ? "settings.address.own.off" : "settings.address.move.do")}
            </Button>
          </>
        }
      >
        <div className="grid min-w-0 gap-4 pt-1">
          {off ? null : (
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-base">
              <dt className="text-muted-foreground">{t("settings.address.move.now")}</dt>
              <dd className="[overflow-wrap:anywhere]">{hostOf(from)}</dd>
              <dt className="text-muted-foreground">{t("settings.address.move.then")}</dt>
              <dd className="font-medium [overflow-wrap:anywhere]">{hostOf(to)}</dd>
            </dl>
          )}
          {off && place.kind === "self" ? (
            <NoOtherWay place={place} />
          ) : (
            <p className="text-muted-foreground [overflow-wrap:anywhere]">
              {off ? offText(place, using) : t("settings.address.move.wrong")}
            </p>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}

export interface Moving {
  /** Where Popcan opens now. Empty when only the server's own address is left. */
  to: string
  /** The address before the tunnel is back */
  earlier?: boolean
  /** The address this browser came by still works */
  open?: boolean
}

function textOf(m: Moving): string {
  if (m.open) return t("settings.address.moved.newText")
  return t(m.to ? "settings.address.moved.closedBack" : "settings.address.moved.closed")
}

function titleOf(m: Moving, place: Place): string {
  if (m.to) return t(m.earlier ? "settings.address.moved.back" : "settings.address.moved.new")
  return t(`settings.address.moved.${place.kind}`)
}

function Here({ place }: { place: Place }) {
  if (place.kind === "self") return <OnServer place={place} />
  if (!place.url)
    return <Text className="text-sm">{t("settings.address.moved.port", { port: String(place.port) })}</Text>
  return <Value value={place.url} what={t("settings.address.here.label")} />
}

/** Takes the place of the panel, whose address is another one now. Everything on it is known before the old one closes. */
export function Moved({ moving, place, onStay }: { moving: Moving; place: Place; onStay: () => void }) {
  const ref = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    const behind = [...document.body.children].filter(
      (e): e is HTMLElement => e instanceof HTMLElement && !e.contains(ref.current) && !e.inert,
    )
    for (const e of behind) e.inert = true
    ref.current?.focus()
    return () => {
      for (const e of behind) e.inert = false
    }
  }, [])
  const url = moving.to || place.url
  return createPortal(
    <div
      role="dialog"
      aria-modal
      aria-labelledby="address-moved"
      className="fixed inset-0 z-50 overflow-y-auto bg-background text-foreground"
    >
      <div className="grid min-h-full min-w-0 px-5 py-12">
        <div className="m-auto grid w-full max-w-md min-w-0 gap-8">
          <PopcanMark size={32} decorative />
          <header className="grid min-w-0 gap-2">
            <h1
              id="address-moved"
              ref={ref}
              tabIndex={-1}
              className="text-2xl font-medium tracking-tight text-balance outline-hidden [overflow-wrap:anywhere]"
            >
              {titleOf(moving, place)}
            </h1>
            <Text>{textOf(moving)}</Text>
          </header>
          <div className="grid min-w-0 gap-3">
            {moving.to ? (
              <Value value={moving.to} what={t("settings.address.moved.address")} />
            ) : (
              <Here place={place} />
            )}
            {url ? (
              <Outside href={url} variant="neutral">
                {t("settings.address.open", { what: hostOf(url) })}
              </Outside>
            ) : null}
            {!moving.to && place.kind === "home" ? (
              <Text className="text-sm">{t("settings.address.moved.atHome")}</Text>
            ) : null}
            {moving.open ? (
              <Act className="justify-self-start" onClick={onStay}>
                {t("settings.address.moved.stay")}
              </Act>
            ) : null}
          </div>
          {moving.to && !moving.open ? (
            <Section title={t("settings.address.moved.fails")} as="h2" className="gap-3 border-t border-border pt-6">
              <Text className="text-sm">
                {t(place.kind === "self" ? "settings.address.moved.failsSelf" : "settings.address.moved.failsHere")}
              </Text>
              <Here place={place} />
            </Section>
          ) : null}
        </div>
      </div>
    </div>,
    document.body,
  )
}
