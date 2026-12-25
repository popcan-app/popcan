import { Field, Input, MoreMenu, Tag, type MoreMenuItem } from "@popcan/ui"
import type { ReactNode } from "react"
import type { StashPersona, StashPersonaAddress, StashPersonaItem } from "../../api/api.gen"
import { t } from "../../i18n"
import { AddButton, addRow, Secret } from "./fields"
import { emptyAddress, nextItemId, PERSONA_NAMES, type PersonaList } from "./stash-model"

const ADDRESS = [
  ["street", "stash.address.street", "col-span-2"],
  ["postalCode", "stash.address.postalCode", ""],
  ["city", "stash.address.city", ""],
  ["region", "stash.address.region", ""],
  ["country", "stash.address.country", ""],
] as const

const LISTS = ["emails", "phones"] as const
const LATER = ["pickups", "extra"] as const

const hide = (hidden: boolean, keeps: boolean, toggle: () => void): MoreMenuItem[] =>
  keeps ? [] : [{ id: "hide", label: t(hidden ? "stash.persona.unhide" : "stash.persona.hide"), onSelect: toggle }]
const remove = (onSelect: () => void): MoreMenuItem => ({
  id: "remove",
  label: t("common.action.remove"),
  tone: "danger",
  onSelect,
})

function Row({ name, items, children }: { name: string; items: readonly MoreMenuItem[]; children: ReactNode }) {
  return (
    <div className="flex min-w-0 items-end gap-1">
      <div className="grid min-w-0 flex-1 gap-2">{children}</div>
      <MoreMenu size="md" className="mb-1" label={t("stash.more.of", { name })} items={items} />
    </div>
  )
}

/** The fields of a persona. A hidden value that is saved is never filled in here: left empty, it stays. */
export function PersonaFields({
  saved,
  value,
  onChange,
}: {
  saved: StashPersona | undefined
  value: StashPersona
  onChange: (next: StashPersona) => void
}) {
  const set = (change: Partial<StashPersona>) => onChange({ ...value, ...change })

  const list = (key: PersonaList) =>
    value[key].map((item) => {
      const change = (next: Partial<StashPersonaItem>) =>
        set({ [key]: value[key].map((x) => (x.id === item.id ? { ...x, ...next } : x)) })
      const name = item.label || t(PERSONA_NAMES[key])
      const hidden = item.sensitive === true
      const keeps = hidden && item.value === "" && (saved?.[key].some((x) => x.id === item.id && x.sensitive) ?? false)
      const named = key === "extra" || item.label !== undefined
      const best = key === "pickups" && value.preferred === item.id
      return (
        <Row
          key={item.id}
          name={name}
          items={[
            ...(key === "pickups" && !best
              ? [{ id: "best", label: t("stash.persona.prefer"), onSelect: () => set({ preferred: item.id }) }]
              : []),
            ...(named ? [] : [{ id: "label", label: t("stash.persona.label"), onSelect: () => change({ label: "" }) }]),
            ...hide(hidden, keeps, () => change({ sensitive: !hidden })),
            remove(() => set({ [key]: value[key].filter((x) => x.id !== item.id) })),
          ]}
        >
          {named && (
            <Field label={t("stash.persona.labelOf", { name: t(PERSONA_NAMES[key]) })}>
              <Input
                dir="auto"
                maxLength={80}
                value={item.label ?? ""}
                onChange={(e) => change({ label: e.target.value })}
              />
            </Field>
          )}
          {best && <Tag className="justify-self-start">{t("stash.persona.preferred")}</Tag>}
          <Field label={name}>
            {hidden ? (
              <Secret
                label={name}
                saved={keeps}
                maxLength={500}
                value={item.value}
                onChange={(next) => change({ value: next })}
              />
            ) : (
              <Input
                dir="auto"
                autoComplete="off"
                maxLength={500}
                value={item.value}
                onChange={(e) => change({ value: e.target.value })}
              />
            )}
          </Field>
        </Row>
      )
    })

  const address = (item: StashPersonaAddress) => {
    const change = (next: Partial<StashPersonaAddress>) =>
      set({ addresses: value.addresses.map((x) => (x.id === item.id ? { ...x, ...next } : x)) })
    const name = item.label || t(PERSONA_NAMES.addresses)
    const hidden = item.sensitive === true
    const known = hidden && (saved?.addresses.some((x) => x.id === item.id && x.sensitive) ?? false)
    const keeps = known && emptyAddress(item)
    return (
      <Row
        key={item.id}
        name={name}
        items={[
          ...(item.label === undefined
            ? [{ id: "label", label: t("stash.persona.label"), onSelect: () => change({ label: "" }) }]
            : []),
          ...hide(hidden, keeps, () => change({ sensitive: !hidden })),
          remove(() => set({ addresses: value.addresses.filter((x) => x.id !== item.id) })),
        ]}
      >
        <fieldset className="grid min-w-0 grid-cols-2 gap-3">
          <legend className="sr-only">{name}</legend>
          {item.label !== undefined && (
            <Field className="col-span-2" label={t("stash.persona.labelOf", { name: t(PERSONA_NAMES.addresses) })}>
              <Input dir="auto" maxLength={80} value={item.label} onChange={(e) => change({ label: e.target.value })} />
            </Field>
          )}
          {ADDRESS.map(([key, label, className]) => (
            <Field key={key} label={t(label)} className={className}>
              {hidden ? (
                <Secret
                  label={t(label)}
                  saved={keeps}
                  maxLength={300}
                  value={item[key] ?? ""}
                  onChange={(next) => change({ [key]: next })}
                />
              ) : (
                <Input
                  dir="auto"
                  autoComplete="off"
                  maxLength={300}
                  value={item[key] ?? ""}
                  onChange={(e) => change({ [key]: e.target.value })}
                />
              )}
            </Field>
          ))}
          {known && <p className="col-span-2 text-xs text-muted-foreground">{t("stash.form.wholeAddress")}</p>}
        </fieldset>
      </Row>
    )
  }

  const hiddenBirthday = value.birthdaySensitive === true
  const keepsBirthday = hiddenBirthday && !value.birthday && saved?.birthdaySensitive === true
  const birthday = value.birthday !== undefined || hiddenBirthday
  const add = (key: PersonaList) => set({ [key]: [...value[key], { id: nextItemId(value, saved), value: "" }] })
  const keepsAny =
    keepsBirthday ||
    [...(saved?.emails ?? []), ...(saved?.phones ?? []), ...(saved?.pickups ?? []), ...(saved?.extra ?? [])].some(
      (x) => x.sensitive,
    ) ||
    (saved?.addresses.some((x) => x.sensitive) ?? false)

  return (
    <>
      <Field label={t("stash.persona.name")}>
        <Input
          dir="auto"
          autoComplete="off"
          maxLength={200}
          value={value.name}
          onChange={(e) => set({ name: e.target.value })}
        />
      </Field>
      {LISTS.map(list)}
      {value.addresses.map(address)}
      {LATER.map(list)}
      {birthday && (
        <Row
          name={t(PERSONA_NAMES.birthday)}
          items={[
            ...hide(hiddenBirthday, keepsBirthday, () => set({ birthdaySensitive: !hiddenBirthday })),
            remove(() => set({ birthday: undefined, birthdaySensitive: undefined })),
          ]}
        >
          <Field
            label={t(PERSONA_NAMES.birthday)}
            description={keepsBirthday ? t("stash.form.savedHidden") : undefined}
          >
            <Input type="date" value={value.birthday ?? ""} onChange={(e) => set({ birthday: e.target.value })} />
          </Field>
        </Row>
      )}
      {keepsAny && <p className="text-xs text-muted-foreground">{t("stash.form.keepHidden")}</p>}
      <div className={addRow}>
        <AddButton onClick={() => add("emails")}>{t(PERSONA_NAMES.emails)}</AddButton>
        <AddButton onClick={() => add("phones")}>{t(PERSONA_NAMES.phones)}</AddButton>
        <AddButton
          onClick={() => set({ addresses: [...value.addresses, { id: nextItemId(value, saved), street: "" }] })}
        >
          {t(PERSONA_NAMES.addresses)}
        </AddButton>
        <AddButton onClick={() => add("pickups")}>{t(PERSONA_NAMES.pickups)}</AddButton>
        {!birthday && (
          <AddButton onClick={() => set({ birthday: "", birthdaySensitive: true })}>
            {t(PERSONA_NAMES.birthday)}
          </AddButton>
        )}
        <AddButton onClick={() => add("extra")}>{t(PERSONA_NAMES.extra)}</AddButton>
      </div>
    </>
  )
}
