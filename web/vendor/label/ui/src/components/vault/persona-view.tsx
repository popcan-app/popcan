import { Plus, X } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Checkbox } from "../checkbox"
import { CopyButton } from "../data-display/copy-button"
import { Empty } from "../empty"
import { Field } from "../field"
import { KeyValueList, KeyValueRow } from "../inspector"
import { Input } from "../input"
import { SectionHeading } from "../section-heading"
import {
  addressText,
  maxPersonaItems,
  personaFieldKey,
  removeById,
  updateById,
  type Persona,
  type PersonaAddress,
  type PersonaItem,
  type PersonaList,
} from "./persona"
import { SecretValue } from "./secret-value"

export interface PersonaViewLabels {
  name: string
  emails: string
  email: string
  phones: string
  phone: string
  addresses: string
  address: string
  birthday: string
  extra: string
  itemLabel: string
  value: string
  street: string
  postalCode: string
  city: string
  region: string
  country: string
  sensitive: string
  add: (list: PersonaList) => string
  remove: (field: string) => string
  copy: (field: string) => string
  copied: string
  reveal: string
  hide: string
  hidden: string
  empty: string
}

export const defaultPersonaViewLabels: PersonaViewLabels = {
  name: "Name",
  emails: "Emails",
  email: "Email",
  phones: "Phones",
  phone: "Phone",
  addresses: "Addresses",
  address: "Address",
  birthday: "Birthday",
  extra: "More",
  itemLabel: "Label",
  value: "Value",
  street: "Street and number",
  postalCode: "Postal code",
  city: "City",
  region: "Region",
  country: "Country",
  sensitive: "Sensitive",
  add: (list) =>
    list === "emails"
      ? "Add email"
      : list === "phones"
        ? "Add phone"
        : list === "addresses"
          ? "Add address"
          : "Add field",
  remove: (field) => `Remove ${field}`,
  copy: (field) => `Copy ${field}`,
  copied: "Copied",
  reveal: "Reveal",
  hide: "Hide",
  hidden: "Hidden",
  empty: "No details yet.",
}

export interface PersonaViewProps extends Omit<ComponentProps<"div">, "children" | "onChange" | "onCopy"> {
  persona: Persona
  editing?: boolean
  disabled?: boolean
  onChange?: (persona: Persona) => void
  onAdd?: (list: PersonaList) => void
  onCopy?: (text: string, key: string) => void
  copiedKey?: string | null
  errors?: Readonly<Record<string, ReactNode>>
  formatBirthday?: (iso: string) => string
  labels?: Partial<PersonaViewLabels>
}

interface ValueProps {
  value: string
  label: string
  fieldKey: string
  sensitive?: boolean
  mono?: boolean
  onCopy?: (text: string, key: string) => void
  copied: boolean
  labels: PersonaViewLabels
}

function PersonaValue({ value, label, fieldKey, sensitive, mono = false, onCopy, copied, labels }: ValueProps) {
  if (sensitive) {
    return (
      <SecretValue
        label={label}
        value={value}
        mono={mono}
        align="end"
        onCopy={onCopy ? (text) => onCopy(text, fieldKey) : undefined}
        copied={copied}
        revealLabel={labels.reveal}
        hideLabel={labels.hide}
        hiddenLabel={labels.hidden}
        copyLabel={labels.copy(label)}
        copiedLabel={labels.copied}
      />
    )
  }
  return (
    <span data-slot="persona-view-value" className="flex min-w-0 items-center justify-end gap-1.5">
      <span className={cn("min-w-0 truncate", mono && "font-mono")} dir="auto" title={value}>
        {value}
      </span>
      {onCopy && (
        <CopyButton
          copied={copied}
          copyLabel={labels.copy(label)}
          copiedLabel={labels.copied}
          onClick={() => onCopy(value, fieldKey)}
        />
      )}
    </span>
  )
}

function rowsOf(persona: Persona, labels: PersonaViewLabels, formatBirthday: (iso: string) => string) {
  const rows: { key: string; label: string; value: string; sensitive?: boolean; mono?: boolean }[] = []
  if (persona.name.trim()) rows.push({ key: personaFieldKey("name"), label: labels.name, value: persona.name })
  for (const item of persona.emails)
    rows.push({
      key: personaFieldKey("emails", item.id),
      label: item.label || labels.email,
      value: item.value,
      sensitive: item.sensitive,
    })
  for (const item of persona.phones)
    rows.push({
      key: personaFieldKey("phones", item.id),
      label: item.label || labels.phone,
      value: item.value,
      sensitive: item.sensitive,
      mono: true,
    })
  for (const address of persona.addresses)
    rows.push({
      key: personaFieldKey("addresses", address.id),
      label: address.label || labels.address,
      value: addressText(address),
      sensitive: address.sensitive,
    })
  if (persona.birthday)
    rows.push({
      key: personaFieldKey("birthday"),
      label: labels.birthday,
      value: formatBirthday(persona.birthday),
      sensitive: persona.birthdaySensitive,
    })
  for (const item of persona.extra ?? [])
    rows.push({
      key: personaFieldKey("extra", item.id),
      label: item.label || labels.value,
      value: item.value,
      sensitive: item.sensitive,
    })
  return rows
}

interface ItemEditorProps {
  list: Exclude<PersonaList, "addresses">
  items: readonly PersonaItem[]
  title: string
  itemName: string
  type?: "email" | "tel" | "text"
  disabled: boolean
  errors?: Readonly<Record<string, ReactNode>>
  onItems: (items: PersonaItem[]) => void
  onAdd?: (list: PersonaList) => void
  labels: PersonaViewLabels
}

function ItemEditor({
  list,
  items,
  title,
  itemName,
  type = "text",
  disabled,
  errors,
  onItems,
  onAdd,
  labels,
}: ItemEditorProps) {
  return (
    <section data-slot="persona-view-list" data-list={list} className="grid min-w-0 gap-1.5">
      <SectionHeading title={title} />
      {items.map((item, index) => {
        const name = `${itemName} ${index + 1}`
        const key = personaFieldKey(list, item.id)
        return (
          <div key={item.id} data-slot="persona-view-item" className="flex min-w-0 flex-wrap items-start gap-1.5">
            <Field label={`${name} · ${labels.itemLabel}`} hideLabel className="w-28 shrink-0">
              <Input
                value={item.label ?? ""}
                placeholder={labels.itemLabel}
                disabled={disabled}
                onChange={(event) => onItems(updateById(items, item.id, { label: event.currentTarget.value }))}
              />
            </Field>
            <Field label={name} hideLabel error={errors?.[key]} className="min-w-40 flex-1">
              <Input
                type={type}
                dir="auto"
                value={item.value}
                disabled={disabled}
                onChange={(event) => onItems(updateById(items, item.id, { value: event.currentTarget.value }))}
              />
            </Field>
            <label className="flex min-h-8 shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
              <Checkbox
                checked={item.sensitive === true}
                disabled={disabled}
                onCheckedChange={(value) => onItems(updateById(items, item.id, { sensitive: value === true }))}
              />
              {labels.sensitive}
            </label>
            <IconButton
              label={labels.remove(name)}
              disabled={disabled}
              className="mt-0.5"
              onClick={() => onItems(removeById(items, item.id))}
            >
              <X aria-hidden />
            </IconButton>
          </div>
        )
      })}
      {onAdd && (
        <Button
          size="sm"
          variant="ghost"
          className="justify-self-start"
          disabled={disabled || items.length >= maxPersonaItems}
          onClick={() => onAdd(list)}
        >
          <Plus aria-hidden />
          {labels.add(list)}
        </Button>
      )}
    </section>
  )
}

interface AddressEditorProps {
  addresses: readonly PersonaAddress[]
  disabled: boolean
  errors?: Readonly<Record<string, ReactNode>>
  onAddresses: (addresses: PersonaAddress[]) => void
  onAdd?: (list: PersonaList) => void
  labels: PersonaViewLabels
}

const addressParts = ["street", "postalCode", "city", "region", "country"] as const

function AddressEditor({ addresses, disabled, errors, onAddresses, onAdd, labels }: AddressEditorProps) {
  return (
    <section data-slot="persona-view-list" data-list="addresses" className="grid min-w-0 gap-1.5">
      <SectionHeading title={labels.addresses} />
      {addresses.map((address, index) => {
        const name = `${labels.address} ${index + 1}`
        return (
          <fieldset
            key={address.id}
            data-slot="persona-view-address"
            className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(9rem,1fr))] gap-2 rounded-lg border border-border p-2.5"
          >
            <legend className="sr-only">{name}</legend>
            <Field label={labels.itemLabel} className="col-span-full">
              <Input
                value={address.label ?? ""}
                disabled={disabled}
                onChange={(event) =>
                  onAddresses(updateById(addresses, address.id, { label: event.currentTarget.value }))
                }
              />
            </Field>
            {addressParts.map((part) => (
              <Field
                key={part}
                label={labels[part]}
                error={errors?.[`${personaFieldKey("addresses", address.id)}.${part}`]}
                className={part === "street" ? "col-span-full" : undefined}
              >
                <Input
                  dir="auto"
                  value={address[part] ?? ""}
                  disabled={disabled}
                  onChange={(event) =>
                    onAddresses(updateById(addresses, address.id, { [part]: event.currentTarget.value }))
                  }
                />
              </Field>
            ))}
            <div className="col-span-full flex min-w-0 flex-wrap items-center justify-between gap-2">
              <label className="flex min-h-8 items-center gap-1.5 text-xs text-muted-foreground">
                <Checkbox
                  checked={address.sensitive === true}
                  disabled={disabled}
                  onCheckedChange={(value) =>
                    onAddresses(updateById(addresses, address.id, { sensitive: value === true }))
                  }
                />
                {labels.sensitive}
              </label>
              <Button
                size="sm"
                variant="danger-ghost"
                disabled={disabled}
                onClick={() => onAddresses(removeById(addresses, address.id))}
              >
                <X aria-hidden />
                {labels.remove(name)}
              </Button>
            </div>
          </fieldset>
        )
      })}
      {onAdd && (
        <Button
          size="sm"
          variant="ghost"
          className="justify-self-start"
          disabled={disabled || addresses.length >= maxPersonaItems}
          onClick={() => onAdd("addresses")}
        >
          <Plus aria-hidden />
          {labels.add("addresses")}
        </Button>
      )}
    </section>
  )
}

const identity = (iso: string) => iso

function PersonaRow({ label, children }: { label: string; children: ReactNode }) {
  return <KeyValueRow label={label} value={children} />
}

function PersonaView({
  persona,
  editing = false,
  disabled = false,
  onChange,
  onAdd,
  onCopy,
  copiedKey = null,
  errors,
  formatBirthday = identity,
  labels: labelOverrides,
  className,
  ...props
}: PersonaViewProps) {
  const labels = { ...defaultPersonaViewLabels, ...labelOverrides }
  const root = cn("grid min-w-0 content-start gap-3.5", className)

  if (!editing) {
    const rows = rowsOf(persona, labels, formatBirthday)
    return (
      <div data-slot="persona-view" data-state="view" className={root} {...props}>
        {rows.length === 0 ? (
          <Empty title={labels.empty} />
        ) : (
          <KeyValueList>
            {rows.map((row) => (
              <PersonaRow key={row.key} label={row.label}>
                <PersonaValue
                  value={row.value}
                  label={row.label}
                  fieldKey={row.key}
                  sensitive={row.sensitive}
                  mono={row.mono}
                  onCopy={onCopy}
                  copied={copiedKey === row.key}
                  labels={labels}
                />
              </PersonaRow>
            ))}
          </KeyValueList>
        )}
      </div>
    )
  }

  const change = (patch: Partial<Persona>) => onChange?.({ ...persona, ...patch })
  const busy = disabled || !onChange
  return (
    <div data-slot="persona-view" data-state="edit" className={root} {...props}>
      <div className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(12rem,1fr))] gap-2">
        <Field label={labels.name} error={errors?.[personaFieldKey("name")]}>
          <Input
            dir="auto"
            autoComplete="off"
            value={persona.name}
            disabled={busy}
            onChange={(event) => change({ name: event.currentTarget.value })}
          />
        </Field>
        <Field label={labels.birthday} error={errors?.[personaFieldKey("birthday")]}>
          <Input
            type="date"
            value={persona.birthday ?? ""}
            disabled={busy}
            onChange={(event) => change({ birthday: event.currentTarget.value || undefined })}
          />
        </Field>
      </div>
      <ItemEditor
        list="emails"
        items={persona.emails}
        title={labels.emails}
        itemName={labels.email}
        type="email"
        disabled={busy}
        errors={errors}
        onItems={(emails) => change({ emails })}
        onAdd={onAdd}
        labels={labels}
      />
      <ItemEditor
        list="phones"
        items={persona.phones}
        title={labels.phones}
        itemName={labels.phone}
        type="tel"
        disabled={busy}
        errors={errors}
        onItems={(phones) => change({ phones })}
        onAdd={onAdd}
        labels={labels}
      />
      <AddressEditor
        addresses={persona.addresses}
        disabled={busy}
        errors={errors}
        onAddresses={(addresses) => change({ addresses })}
        onAdd={onAdd}
        labels={labels}
      />
      <ItemEditor
        list="extra"
        items={persona.extra ?? []}
        title={labels.extra}
        itemName={labels.value}
        disabled={busy}
        errors={errors}
        onItems={(extra) => change({ extra })}
        onAdd={onAdd}
        labels={labels}
      />
    </div>
  )
}

export { PersonaView }
