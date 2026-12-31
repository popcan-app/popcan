import { CopyField, Field, Input, SecretValue } from "@popcan/ui"
import { useId, useState } from "react"
import type { DeviceKey, DeviceKeys, NewDeviceKey } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine } from "../../lib/act"
import { useCopied } from "../../lib/clipboard"
import { useNow } from "../../lib/use-now"
import { Act, Ask, Dlg, DlgActions, Group, NoRows, Quiet, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"

const MAX_NAME = 80
const MINUTE = 60_000

/** The devices that open one app with a key. */
export function KeyList({
  data,
  untitled,
  onConnect,
  onEnd,
}: {
  data: DeviceKeys
  /** Where the title around it says it already */
  untitled?: boolean
  onConnect: () => void
  onEnd: (key: DeviceKey) => void
}) {
  const now = useNow(MINUTE)
  const [asked, setAsked] = useState<DeviceKey>()
  return (
    <>
      <Group
        title={untitled ? undefined : t("devicekeys.title")}
        description={untitled ? undefined : t("devicekeys.text")}
        action={data.address !== "" && <Act onClick={onConnect}>{t("devicekeys.connect")}</Act>}
      >
        {data.keys.length === 0 && (
          <NoRows>{t(data.address === "" ? "devicekeys.noAddress" : "devicekeys.none")}</NoRows>
        )}
        {data.keys.map((k) => (
          <Row
            key={k.id}
            label={<bdi>{k.person ? t("devicekeys.of", { name: k.name, person: k.person }) : k.name}</bdi>}
            hint={k.used ? t("devicekeys.used", { when: saidWhen(k.used, now) }) : t("devicekeys.unused")}
          >
            <Act
              variant="danger-ghost"
              aria-label={t("devicekeys.endOf", { name: k.name })}
              onClick={() => setAsked(k)}
            >
              {t("devicekeys.end")}
            </Act>
          </Row>
        ))}
      </Group>
      <Ask
        open={asked !== undefined}
        onClose={() => setAsked(undefined)}
        title={t("devicekeys.endQuestion", { name: asked?.name ?? "" })}
        description={t("devicekeys.endHint")}
        confirm={t("devicekeys.end")}
        tone="danger"
        onConfirm={() => asked && onEnd(asked)}
      />
    </>
  )
}

/** Asks for the name of a device before its key is made. */
export function NameDialog({
  app,
  phones,
  busy,
  error,
  onClose,
  onName,
}: {
  app: string
  phones: string
  busy?: boolean
  error?: string
  onClose: () => void
  onName: (name: string) => void
}) {
  const form = useId()
  const [name, setName] = useState("")
  return (
    <Dlg
      onClose={onClose}
      title={t("devicekeys.newTitle", { app })}
      description={t("devicekeys.newText", { app })}
      footer={
        <DlgActions
          onCancel={onClose}
          form={form}
          label={t("devicekeys.make")}
          busy={busy === true}
          disabled={!name.trim()}
        />
      }
    >
      <form
        id={form}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!busy && name.trim()) onName(name.trim())
        }}
      >
        {phones && <Quiet>{phones}</Quiet>}
        <Field label={t("devicekeys.name")} description={t("devicekeys.nameHint")}>
          <Input
            name="device-name"
            dir="auto"
            autoComplete="off"
            maxLength={MAX_NAME}
            placeholder={t("devicekeys.nameExample")}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </Field>
        <ErrorLine text={error} />
      </form>
    </Dlg>
  )
}

function Plain({ label, value, copied, onCopy }: { label: string; value: string } & ReturnType<typeof useCopied>) {
  return (
    <div className="grid min-w-0 gap-1.5">
      <span className="text-sm font-medium">{label}</span>
      <CopyField {...kitProps.copyField} wrap label={label} value={value} copied={copied === value} onCopy={onCopy} />
    </div>
  )
}

/** What to enter on the device. The server tells the key only once. */
export function ReadyDialog({ made, data, onClose }: { made: NewDeviceKey; data: DeviceKeys; onClose: () => void }) {
  const { copied, onCopy } = useCopied()
  return (
    <Dlg
      sticky
      onClose={onClose}
      title={t("devicekeys.readyTitle", { name: made.key.name })}
      description={t("devicekeys.readyHow")}
      footer={<Act onClick={onClose}>{t("common.action.done")}</Act>}
    >
      {data.phones && <Quiet>{data.phones}</Quiet>}
      <Plain label={t("devicekeys.header")} value={data.header} copied={copied} onCopy={onCopy} />
      <div className="grid min-w-0 gap-1.5">
        <span className="text-sm font-medium">{t("devicekeys.value")}</span>
        <SecretValue
          {...kitProps.secretValue}
          label={t("devicekeys.value")}
          value={made.value}
          copied={copied === made.value}
          onCopy={onCopy}
        />
      </div>
      <Plain label={t("devicekeys.address")} value={data.address} copied={copied} onCopy={onCopy} />
      <Quiet>{t("devicekeys.once")}</Quiet>
    </Dlg>
  )
}
