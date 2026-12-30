import { RadioGroup, RadioGroupItem, Tag } from "@popcan/ui"
import type { ServerAppStorage, ServerAppStorageAsk, StorageOffer } from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { Act, Group, Quiet, Row } from "../settings/quiet"
import { offerText } from "../storage/move"
import { ADD } from "../storage/paths"
import { Notice, Section } from "./bits"

/** For each kind of files the id of a storage, or nothing for the app's own folder. As `storage` of server-apps-apply takes it. */
export type StorageChoice = Record<string, string>

const FOLDER = "folder"
const open = (s: ServerAppStorage) => s.offers.filter((o) => !o.why)

/** What is chosen before the owner says anything: the usual storage, one an app cannot do without, else the folder. */
export function firstStorage(s: ServerAppStorage | undefined): StorageChoice {
  if (!s) return {}
  const free = open(s)
  const usual = free.find((o) => o.usual)?.id
  return Object.fromEntries(
    s.asks.map((a) => [a.slot, a.needed ? (usual ?? free[0]?.id ?? "") : a.folder ? "" : (usual ?? "")]),
  )
}

/** Whether an app has all it cannot do without. */
export const storageFits = (s: ServerAppStorage | undefined, chosen: StorageChoice): boolean =>
  s?.asks.every((a) => !a.needed || open(s).some((o) => o.id === chosen[a.slot])) ?? true

function saysOf(ask: ServerAppStorageAsk, offer: StorageOffer | undefined): string {
  if (!offer) return t("storage.choice.saysFolder")
  const says =
    offer.warning === "no-backup"
      ? t("storage.choice.saysOutside")
      : offer.warning === "same-disk"
        ? t("storage.choice.saysDisk")
        : offer.warning === "same-account"
          ? t("storage.choice.saysAccount")
          : t("storage.choice.saysOwn")
  return ask.folder ? `${says} ${t("storage.choice.emptied")}` : says
}

const wrap =
  "[&_[id$=-description]]:text-sm [&_[id$=-description]]:text-pretty [&_[id$=-description]]:whitespace-normal [&_[id$=-label]]:whitespace-normal"

const AddOne = () => <Act onClick={() => navigate(ADD)}>{t("storage.choice.add")}</Act>

/** Where the files of an app go, asked before it is installed. */
export function StorageChoiceForm({
  storage,
  title,
  value,
  onValue,
}: {
  storage: ServerAppStorage | undefined
  title: string
  value: StorageChoice
  onValue: (next: StorageChoice) => void
}) {
  if (!storage || storage.asks.length === 0) return null
  const free = open(storage)
  return storage.asks.map((ask) => {
    if (ask.needed && free.length === 0)
      return (
        <Notice key={ask.slot} title={t("storage.choice.needed", { app: title })} end={<AddOne />}>
          {t(storage.offers.length > 0 ? "storage.choice.neededNone" : "storage.choice.neededText", { ask: ask.ask })}
        </Notice>
      )
    if (storage.offers.length === 0)
      return (
        <Group key={ask.slot} title={t("storage.choice.files")}>
          <Row label={ask.ask} hint={t("storage.choice.none")}>
            <AddOne />
          </Row>
        </Group>
      )
    const question = t("storage.choice.title", { ask: ask.ask })
    const chosen = value[ask.slot] ?? ""
    return (
      <Section key={ask.slot} title={question} text={t("storage.choice.hint")}>
        <div className="grid min-w-0 gap-3">
          <RadioGroup
            variant="row"
            aria-label={question}
            value={chosen || (ask.needed ? "" : FOLDER)}
            onValueChange={(id) => onValue({ ...value, [ask.slot]: id === FOLDER ? "" : id })}
            className={wrap}
          >
            {storage.offers.map((o) => (
              <RadioGroupItem
                key={o.id}
                value={o.id}
                label={
                  <span className="inline-flex flex-wrap items-center gap-2">
                    {o.name}
                    {o.usual && <Tag tone="outline">{t("storage.choice.usual")}</Tag>}
                  </span>
                }
                description={offerText(o, t("storage.choice.outside"))}
                disabled={o.why !== undefined}
              />
            ))}
            {!ask.needed && (
              <RadioGroupItem
                value={FOLDER}
                label={t("storage.choice.folder")}
                description={t("storage.choice.folderText")}
              />
            )}
          </RadioGroup>
          {(chosen || !ask.needed) && (
            <div role="status">
              <Quiet>
                {saysOf(
                  ask,
                  storage.offers.find((o) => o.id === chosen),
                )}
              </Quiet>
            </div>
          )}
        </div>
      </Section>
    )
  })
}
