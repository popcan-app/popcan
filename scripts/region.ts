import { mkdtemp, readdir, rm } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join } from "node:path"

const target = join(import.meta.dir, "../internal/region/tables.json")
const npm = "https://registry.npmjs.org"
const sources = {
  core: [`${npm}/cldr-core/-/cldr-core-49.1.0.tgz`, "d8448a6546c57fc542cd46e67fc29c4b6cd6864395d58b4b353d9f72f22415bc"],
  dates: [
    `${npm}/cldr-dates-full/-/cldr-dates-full-49.1.0.tgz`,
    "932dede2fac716d900a5fb9ac3ebb281b6b778e43243f84ddf54b04312e6f632",
  ],
  zoneNames: [
    `${npm}/cldr-bcp47/-/cldr-bcp47-49.1.0.tgz`,
    "5fda39ad5cce729366aa430bb5389a105f7b6f42507fc6af1fb603cb2102c902",
  ],
  zones: [
    "https://data.iana.org/time-zones/releases/tzdata2026f.tar.gz",
    "01b4a91cec5167ed48c11e8ab78f2048cead78ce94b0cafcad0ae8c5a3044d3d",
  ],
} as const

// These name a clock and no place, although the data files them under one.
const clocks = new Set(["CET", "MET", "EET", "WET", "EST", "MST", "HST"])

const work = await mkdtemp(join(tmpdir(), "region-"))
try {
  await Promise.all(Object.entries(sources).map(([name, [address, sum]]) => bring(name, address, sum)))
  await Bun.write(target, `${JSON.stringify(await tables(), null, 2)}\n`)
} finally {
  await rm(work, { recursive: true, force: true })
}

async function bring(name: string, address: string, sum: string) {
  const r = await fetch(address)
  if (!r.ok) throw new Error(`${address} answered ${r.status}`)
  const body = await r.arrayBuffer()
  if (new Bun.CryptoHasher("sha256").update(body).digest("hex") !== sum)
    throw new Error(`${address} is another file than the one named here`)
  const file = join(work, `${name}.tgz`)
  await Bun.write(file, body)
  await Bun.$`mkdir ${join(work, name)} && tar -xzf ${file} -C ${join(work, name)}`.quiet()
}

function json<T>(...path: string[]): Promise<T> {
  return Bun.file(join(work, ...path)).json() as Promise<T>
}

async function rows(file: string): Promise<string[][]> {
  const text = await Bun.file(join(work, "zones", file)).text()
  return text
    .split("\n")
    .filter((l) => l !== "" && !l.startsWith("#"))
    .map((l) => l.split("\t"))
}

async function tables() {
  const supplemental = ["core", "package", "supplemental"]
  const { supplemental: week } = await json<{ supplemental: { weekData: { firstDay: Record<string, string> } } }>(
    ...supplemental,
    "weekData.json",
  )
  const { supplemental: time } = await json<{ supplemental: { timeData: Record<string, { _preferred: string }> } }>(
    ...supplemental,
    "timeData.json",
  )
  const { supplemental: likely } = await json<{ supplemental: { likelySubtags: Record<string, string> } }>(
    ...supplemental,
    "likelySubtags.json",
  )
  const locales = new Set(await readdir(join(work, "dates", "package", "main")))

  // ISO has no code for Kosovo, CLDR and browsers have.
  const countries = [...(await rows("iso3166.tab")).map((r) => r[0] ?? ""), "XK"].toSorted()
  const days: Record<string, string[]> = { sun: [], sat: [], fri: [] }
  const orders: Record<string, string[]> = { MDY: [], YMD: [] }
  const twelve: string[] = []
  const monthFirst: string[] = []
  for (const c of countries) {
    days[week.weekData.firstDay[c] ?? "mon"]?.push(c)
    const { _preferred: clock } = time.timeData[c] ?? { _preferred: "H" }
    if (clock.startsWith("h")) twelve.push(c)
    const english = `en-Latn-${c}`
    const main = await order(likely.likelySubtags[`und-${c}`] ?? english, locales)
    orders[main]?.push(c)
    if (main === "MDY" && (!locales.has(`en-${c}`) || (await order(english, locales)) === "MDY")) monthFirst.push(c)
  }
  return {
    countries: countries.join(" "),
    week: joined(days),
    twelve: twelve.join(" "),
    order: joined(orders),
    monthFirst: monthFirst.join(" "),
    zones: await zones(),
  }
}

function joined(lists: Record<string, string[]>): Record<string, string> {
  return Object.fromEntries(Object.entries(lists).map(([k, v]) => [k, v.join(" ")]))
}

/** The order in which a language writes a short date in a country. */
async function order(tag: string, locales: ReadonlySet<string>): Promise<string> {
  const [language = "", script = "", country = ""] = tag.split("-")
  const locale = [
    `${language}-${script}-${country}`,
    `${language}-${country}`,
    `${language}-${script}`,
    language === "en" && country !== "US" ? "en-001" : language,
  ].find((l) => locales.has(l))
  if (locale === undefined) return language === "en" ? "DMY" : order(`en-Latn-${country}`, locales)
  const d = await json<{
    main: Record<
      string,
      { dates: { calendars: { gregorian: { dateFormats: { short: string | { _value: string } } } } } }
    >
  }>("dates", "package", "main", locale, "ca-gregorian.json")
  const short = d.main[locale]?.dates.calendars.gregorian.dateFormats.short ?? ""
  const { _value: pattern } = typeof short === "string" ? { _value: short } : short
  return [...new Set(pattern.toUpperCase().replaceAll(/[^DMY]/g, ""))].join("")
}

async function zones(): Promise<Record<string, string>> {
  const found = new Map<string, string>()
  for (const [country = "", , zone = ""] of await rows("zone.tab")) found.set(zone, country)
  const { keyword } = await json<{ keyword: { u: { tz: Record<string, string | { _alias?: string }> } } }>(
    "zoneNames",
    "package",
    "bcp47",
    "timezone.json",
  )
  for (const z of Object.values(keyword.u.tz)) {
    if (typeof z === "string") continue
    const { _alias: aliases = "" } = z
    const names = aliases.split(" ").filter((n) => n !== "")
    const country = names.map((n) => found.get(n)).find((c) => c !== undefined)
    if (country === undefined) continue
    for (const n of names) if (!found.has(n) && !clocks.has(n)) found.set(n, country)
  }
  const by = new Map<string, string[]>()
  for (const [zone, country] of found) by.set(country, [...(by.get(country) ?? []), zone])
  return Object.fromEntries([...by.keys()].toSorted().map((c) => [c, (by.get(c) ?? []).toSorted().join(" ")]))
}
