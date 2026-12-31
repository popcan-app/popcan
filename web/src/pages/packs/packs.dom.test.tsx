import { afterEach, expect, mock, test } from "bun:test"
import { serverAppsRemove } from "../../api/api.gen"
import { click, type, button, byText, until, type Mounted } from "../../testing/dom"
import { named, openPage, restore, serve, setNarrow, type Sent } from "../../testing/page"
import { conflict, header, row, share, source, view } from "../../testing/packs"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Apps } = await import("../apps")

type Answers = Parameters<typeof serve>[0]
const PACK = "/packs/community/pizza"
const AT = "/apps/packs/community/pizza"
let page: Mounted | undefined

afterEach(async () => {
  page?.unmount()
  page = undefined
  // The same POST within half a second gets the first answer again; another change between them ends that.
  serve({ "DELETE /server-apps/none": {} })
  await serverAppsRemove({ app: "none" })
  restore()
  setNarrow(false)
})

const settings = [{ key: "serverapps.enabled", value: "true", kind: "string", group: "x", isSet: true }]
const has = (text: string) => document.body.textContent?.includes(text) ?? false
const says = (text: string) => until(() => has(text), text)
const gone = (text: string) => until(() => !has(text), `no ${text}`)
const at = (path: string) => until(() => location.pathname + location.search === path, path)
const inDialog = (name: string) => until(() => byText('[role$="dialog"] button', name), name)
const names = (label: string) =>
  [...document.querySelectorAll(`ul[aria-label="${label}"] h3`)].map((h) => h.textContent)
const radio = (name: string, n = 0) =>
  until(
    () => [...document.querySelectorAll<HTMLElement>('[role="radio"]')].filter((r) => labelOf(r).startsWith(name))[n],
    name,
  )
const labelOf = (e: HTMLElement) =>
  (
    e.getAttribute("aria-label") ??
    e
      .getAttribute("aria-labelledby")
      ?.split(" ")
      .map((id) => document.getElementById(id)?.textContent ?? "")
      .join(" ") ??
    e.closest("label")?.textContent ??
    document.querySelector(`label[for="${e.id}"]`)?.textContent ??
    ""
  ).trim()
const refuse = (status: number, code: string) => () =>
  new Response(JSON.stringify({ code, detail: "server words" }), { status })

async function open(path: string, answers: Answers): Promise<Sent[]> {
  const sent = serve({ "/settings": settings, "/packs": [row()], ...answers })
  page = await openPage(path, Apps)
  return sent
}

const menu = async (name: string) => {
  const more = await until(() => document.querySelector<HTMLElement>('button[aria-haspopup="menu"]'), "the menu")
  await click(more)
  await click(await until(() => named(name, "[role=menuitem]"), name))
}

test("the list parts what is here, what can be added and what does not fit, and searches", async () => {
  await open("/apps/packs", {
    "/packs": [
      row({ header: header({ id: "mine", name: "Mine" }), state: "added", waiting: 3 }),
      row(),
      row({ header: header({ id: "old", name: "Old" }), fits: "app" }),
    ],
  })
  await says("Version 3 is ready")
  expect(names("Yours")).toEqual(["Mine"])
  expect(names("For your phone")).toEqual(["Pizza"])
  expect(names("Not for here now")).toEqual(["Old"])
  expect(has("Update the app first")).toBe(true)
  await type('input[type="search"]', "zebra")
  await says("No pack for “zebra”")
  await at("/apps/packs?q=zebra")
  await click(await button("All packs"))
  await says("Pizza")
})

test("a pack is added after the notice, with the card the owner saw", async () => {
  let agreed = false
  const sent = await open(AT, {
    [PACK]: view(),
    "/packs/notice": () => ({ agreed, version: 1 }),
    "POST /packs/notice": () => {
      agreed = true
      return { agreed, version: 1 }
    },
    [`POST ${PACK}/add`]: () => (agreed ? view({ state: "adding" }) : refuse(409, "notice")()),
  })
  await says("Pays: order again")
  await click(await button("Add"))
  await says("Other people made these.")
  await click(await inDialog("I agree"))
  await until(() => sent.filter((s) => s.path.endsWith("/add")).length === 2, "the second try")
  expect(sent.at(-1)?.body).toEqual({ digest: "d1", cardHash: "card1" })
})

test("no yes to the notice adds nothing", async () => {
  const sent = await open(AT, {
    [PACK]: view(),
    "/packs/notice": { agreed: false, version: 1 },
    [`POST ${PACK}/add`]: refuse(409, "notice"),
  })
  await click(await button("Add"))
  await click(await inDialog("Cancel"))
  await gone("Other people made these.")
  expect(sent.map((s) => s.path)).toEqual([`${PACK}/add`])
})

test("a needed setting comes first", async () => {
  const sent = await open(AT, {
    [PACK]: view({ settings: [{ default: "", kind: "text", label: "City", name: "city", needed: true, value: "" }] }),
    [`POST ${PACK}/add`]: view({ state: "adding" }),
  })
  await click(await button("Add"))
  await says("Fill in what is needed first.")
  expect(sent).toEqual([])
  await type('section[aria-label="Before it starts"] input', "Riga")
  await click(await button("Add"))
  await until(() => sent.length === 1, "the add")
  expect(sent[0]?.body).toEqual({ digest: "d1", cardHash: "card1", settings: { city: "Riga" } })
})

test("a pack in place of an own skill asks first", async () => {
  const sent = await open(AT, {
    [PACK]: view({ ownSkill: true }),
    [`POST ${PACK}/add`]: view({ state: "adding" }),
  })
  await says("You have a skill for this app")
  await click(await button("Use this one instead"))
  expect(sent).toEqual([])
  await click(await inDialog("Use this one instead"))
  await until(() => sent.length === 1, "the add")
  expect(sent[0]?.body).toEqual({ digest: "d1", cardHash: "card1", replace: true })
})

for (const [fits, words] of [
  ["popcan", "Update Popcan first."],
  ["app", "too old for this pack"],
  ["signer", "signed by somebody else"],
  ["processor", "another type of processor"],
  ["broken", "The authors say why: it hangs"],
  ["withdrawn", "The reason it gives: it stole"],
  ["refused", "workflows/a.ts, line 3"],
] as const)
  test(`a pack that does not fit says why: ${fits}`, async () => {
    await open(AT, {
      [PACK]: view({
        fits,
        header: header({ broken: { since: "2026-12-01", why: "it hangs" } }),
        ...(fits === "withdrawn" && { withdrawn: { on: "2026-12-01", pack: "pizza", versions: [2], why: "it stole" } }),
        ...(fits === "refused" && { problems: [{ code: "x", file: "workflows/a.ts", line: 3, text: "no" }] }),
      }),
    })
    await says(words)
    expect(byText("button", "Add")).toBeFalsy()
  })

test("a card that changed is not added but read again", async () => {
  let asked = 0
  await open(AT, {
    [PACK]: () => {
      asked++
      return view()
    },
    [`POST ${PACK}/add`]: refuse(409, "changed"),
  })
  await click(await button("Add"))
  await until(() => asked > 1, "a second look")
})

test("a step that waits for the owner goes on, is left out, or a failed one goes to an agent", async () => {
  let state: "asks" | "failed" = "asks"
  const sent = await open(AT, {
    [PACK]: () =>
      view({
        state: "adding",
        steps: [
          { name: "app", state: "done" },
          { name: "signin", state, code: "signin" },
          { name: "done", state: "waits" },
        ],
      }),
    [`POST ${PACK}/step`]: () => {
      state = "failed"
      return view()
    },
    [`POST ${PACK}/join`]: { chat: "c9" },
  })
  await says("Sign in to the app on the phone, then go on.")
  await click(await button("Go on"))
  expect(sent[0]?.body).toEqual({ name: "signin", do: "again" })
  await click(await button("Leave it out"))
  await until(() => sent.length === 2, "the skip")
  expect(sent[1]?.body).toEqual({ name: "signin", do: "skip" })
  await click(await button("Let an agent look"))
  await at("/agent/c9")
})

test("a pack whose last step waits is here already", async () => {
  await open(AT, {
    [PACK]: view({ state: "adding", installed: 2, steps: [{ name: "first", state: "failed", code: "first" }] }),
  })
  await says("The first run did not work. You can use the pack all the same.")
  expect(named("Open its skill", "a")?.getAttribute("href")).toBe("/skills/pizza")
  expect(byText("button", /^Stay with/)).toBeUndefined()
  await menu("Keep it as my own")
})

test("an update that stopped can stay with the version before", async () => {
  const sent = await open(AT, {
    [PACK]: view({
      state: "failed",
      installed: 1,
      steps: [{ name: "land", state: "failed", code: "tests" }],
    }),
    [`POST ${PACK}/back`]: view({ state: "added", installed: 1 }),
  })
  await says("It did not pass its own tests here")
  await click(await button("Stay with version 1"))
  await until(() => sent[0]?.path === `${PACK}/back`, "the way back")
})

const waiting = (more: Parameters<typeof view>[0] = {}) =>
  view({ state: "added", installed: 1, waiting: 2, header: header({ news: "Faster." }), ...more })

test("an update keeps the changes of the owner and shows what is new", async () => {
  const sent = await open(AT, {
    [PACK]: waiting({
      changes: [conflict({ conflict: false, new: false, why: "" })],
      can: { functions: ["pizza#orderAgain"], hash: "c", lines: [{ kind: "sends", what: "pizza#tell", new: true }] },
    }),
    [`POST ${PACK}/update`]: waiting({ state: "adding" }),
  })
  await says("You changed one file. Your changes stay.")
  expect(has("Faster.")).toBe(true)
  expect(has("New in this version")).toBe(true)
  await click(await button("Update"))
  await until(() => sent.length === 1, "the update")
  expect(sent[0]?.body).toEqual({ digest: "d1", cardHash: "card1" })
})

test("each conflict wants an answer, and the update carries them with the new card", async () => {
  const two = [conflict(), conflict({ path: "workflows/pizza/old.ts", why: "new-deleted", offers: ["mine", "new"] })]
  const sent = await open(AT, {
    [PACK]: waiting({ changes: two }),
    [`POST ${PACK}/card`]: ({ body }: Sent) => {
      const { choices } = body as { choices: Record<string, "mine" | "new"> }
      return waiting({
        cardHash: `card${Object.keys(choices).length + 1}`,
        changes: two.map((c) => conflict(Object.assign({}, c, { choice: choices[c.path] ?? "" }))),
      })
    },
    [`POST ${PACK}/update`]: waiting({ state: "adding" }),
  })
  await says("2 files need your decision")
  expect(byText("button", "Update")?.hasAttribute("disabled")).toBe(true)
  await click(await radio("Keep mine"))
  await says("One file needs your decision")
  await click(await radio("Take the new one", 1))
  await says("All decided.")
  await click(await button("Update"))
  await until(() => sent.at(-1)?.path === `${PACK}/update`, "the update")
  expect(sent.at(-1)?.body).toEqual({
    digest: "d1",
    cardHash: "card3",
    choices: { "workflows/pizza/index.ts": "mine", "workflows/pizza/old.ts": "new" },
  })
})

test("both versions of a file are shown side by side", async () => {
  await open(AT, {
    [PACK]: waiting({ changes: [conflict()] }),
    [`${PACK}/file`]: (_: Sent, url: URL) =>
      new Response(url.searchParams.get("of") === "mine" ? "const a = 1\n" : "const a = 2\n"),
  })
  await click(await until(() => byText("summary", /^See the difference/), "the difference"))
  await says("const a = 2")
  expect(has("const a = 1")).toBe(true)
})

test("an agent joins two versions in a chat", async () => {
  await open(AT, { [PACK]: waiting({ changes: [conflict()] }), [`POST ${PACK}/join`]: { chat: "c1" } })
  await click(await button("Let an agent join them"))
  await at("/agent/c1")
})

test("own changes that break the new version stop the update", async () => {
  await open(AT, { [PACK]: waiting({ failing: ["orderAgain: no button"], changes: [conflict({ why: "failing" })] }) })
  await says("orderAgain: no button")
  expect(byText("button", "Update")?.hasAttribute("disabled")).toBe(true)
})

test("a pack its source took back is paused, and runs again when the owner says so", async () => {
  const withdrawn = { on: "2026-12-01", pack: "pizza", versions: [2], why: "it stole" }
  let anyway = false
  const sent = await open(AT, {
    [PACK]: () =>
      anyway
        ? view({ state: "added", installed: 2, withdrawn, anyway })
        : view({ state: "stopped", installed: 2, withdrawn, fits: "withdrawn" }),
    [`POST ${PACK}/anyway`]: () => {
      anyway = true
      return view()
    },
  })
  await says("The source took this back: it stole")
  await click(await button("Run it anyway"))
  await says("You let it run although the source took it back")
  expect(sent[0]?.path).toBe(`${PACK}/anyway`)
})

test("a pack nobody offers any more goes on", async () => {
  await open(AT, { [PACK]: view({ state: "added", installed: 2, gone: true }) })
  await says("No longer offered. Yours keeps working.")
})

test("an address without a pack says so", async () => {
  await open(AT, {})
  await says("This pack is not here any more.")
})

const installed = view({ state: "added", installed: 2, back: 1, changes: [conflict({ conflict: false, new: false })] })

test("a pack goes back, is kept as an own one, and is taken away with what it stored", async () => {
  const sent = await open(AT, {
    [PACK]: installed,
    [`POST ${PACK}/back`]: installed,
    [`DELETE ${PACK}`]: {},
  })
  await says("You changed one file")
  await menu("Go back")
  await says("Go back to version 1?")
  await click(await inDialog("Go back"))
  await until(() => sent[0]?.path === `${PACK}/back`, "the way back")
  await gone("Go back to version 1?")
  await menu("Take away")
  await says("You changed one file. It goes too: index.ts")
  await click(await radio("Delete what it stored too"))
  await click(await inDialog("Take away"))
  await at("/apps/packs")
  expect(sent.at(-1)).toMatchObject({ method: "DELETE", path: PACK })
})

test("the way back names the files that were changed since the update", async () => {
  await open(AT, { [PACK]: { ...installed, backLoses: ["workflows/tool/index.ts", "workflows/tool/parse.ts"] } })
  await says("You changed one file")
  await menu("Go back")
  await says("You changed 2 files since. Those changes are lost: index.ts, parse.ts")
})

test("a pack is kept as an own one", async () => {
  const sent = await open(AT, { [PACK]: installed, [`POST ${PACK}/keep`]: view() })
  await says("You changed one file")
  await menu("Keep it as my own")
  await click(await inDialog("Keep it as my own"))
  await at("/apps/packs")
  expect(sent[0]?.path).toBe(`${PACK}/keep`)
})

const SOURCES = "/apps/packs/sources"

test("a public place is added by its address", async () => {
  const sent = await open(SOURCES, {
    "/packs/sources": [source({ id: "community", community: true, name: "Popcan community" })],
    "POST /packs/sources": source(),
  })
  await says("Checked and merged by a person at Popcan")
  expect(named("Remove Popcan community")).toBeUndefined()
  await click(await button("Add a place"))
  await click(await inDialog("Add a place"))
  await says("Type the address of a repository.")
  await type('[role="dialog"] input[inputmode="url"]', "https://git.example/ada/packs")
  await type('[role="dialog"] input[maxlength="40"]', "Ada")
  await click(await inDialog("Add a place"))
  await until(() => sent.length === 1, "the place")
  expect(sent[0]?.body).toEqual({ name: "Ada", address: "https://git.example/ada/packs", access: "public" })
  await until(() => !document.querySelector('[role="dialog"]'), "the end of the dialog")
})

test("a private place shows its key, then is looked at", async () => {
  const mine = source({ access: "key", publicKey: "ssh-ed25519 AAAA", readAt: 0, packs: 0 })
  let there = false
  const sent = await open(SOURCES, {
    "/packs/sources": () => (there ? [mine] : []),
    "POST /packs/sources": () => {
      there = true
      return mine
    },
    "POST /packs/sources/s1/look": source(),
  })
  await click(await button("Add a place"))
  await type('[role="dialog"] input[inputmode="url"]', "git@git.example:ada/packs")
  await type('[role="dialog"] input[maxlength="40"]', "Ada")
  await click(await radio("It is private"))
  await click(await inDialog("Add a place"))
  await says("ssh-ed25519 AAAA")
  expect(sent[0]?.body).toMatchObject({ access: "key" })
  await click(await inDialog("The key is there"))
  await until(() => sent.at(-1)?.path === "/packs/sources/s1/look", "the look")
})

test("an address nobody can use is said in words", async () => {
  await open(SOURCES, { "/packs/sources": [], "POST /packs/sources": refuse(422, "") })
  await click(await button("Add a place"))
  await type('[role="dialog"] input[inputmode="url"]', "x")
  await type('[role="dialog"] input[maxlength="40"]', "X")
  await click(await inDialog("Add a place"))
  await says("This name or address cannot be used")
})

for (const [status, code, words] of [
  [422, "no-packs", "There are no packs at this address."],
  [422, "denied", "The site does not let Popcan in."],
  [422, "missing", "There is no repository at this address."],
  [409, "limit", "There is no room for another place."],
  [503, "unavailable", "The site does not answer."],
] as const)
  test(`a place that cannot be added says why: ${code}`, async () => {
    await open(SOURCES, { "/packs/sources": [], "POST /packs/sources": refuse(status, code) })
    await click(await button("Add a place"))
    await type('[role="dialog"] input[inputmode="url"]', "https://git.example/x")
    await type('[role="dialog"] input[maxlength="40"]', "X")
    await click(await inDialog("Add a place"))
    await says(words)
  })

test("a place is switched off, trusted anew and removed", async () => {
  const sent = await open(SOURCES, {
    "/packs/sources": [source({ error: "host-key", listBroken: true })],
    "POST /packs/sources/s1/off": source({ off: true }),
    "POST /packs/sources/s1/host": source(),
    "DELETE /packs/sources/s1": {},
  })
  await says("The site shows another key than before, so Popcan stopped reading it.")
  await says("Its list of what it took back cannot be read.")
  await click(await button("Trust the new key"))
  await click(await inDialog("Trust the new key"))
  await until(() => sent.length === 1, "the trust")
  await until(() => !document.querySelector('[role="alertdialog"]'), "the end of the question")
  await click(await until(() => document.querySelector<HTMLElement>('[role="switch"]:not([disabled])'), "the switch"))
  await until(() => sent.length === 2, "the switch")
  expect(sent[1]?.body).toEqual({ off: true })
  await click(await until(() => named("Remove Ada"), "remove"))
  await click(await inDialog("Remove"))
  await until(() => sent.at(-1)?.method === "DELETE", "the removal")
})

const SHARE = "/apps/packs/share/sh1"

test("what was found wants an answer, and a secret can not stay", async () => {
  const finds = [
    { file: "workflows/pizza/index.ts", kind: "mail" as const, line: 4, text: "ada@mail.example" },
    { file: "workflows/pizza/index.ts", kind: "secret" as const, line: 9, text: "k1", secret: true },
  ]
  const sent = await open(SHARE, {
    "/packs/share/sh1": share({ finds, ready: false }),
    "PUT /packs/share/sh1": share(),
  })
  await says("Popcan found 2 things that may be yours")
  expect(
    [...document.querySelectorAll<HTMLElement>('[role="radio"]')].filter((r) => labelOf(r) === "This is fine"),
  ).toHaveLength(1)
  expect(byText("button", "Send")?.hasAttribute("disabled")).toBe(true)
  await click(await radio("Make it a setting"))
  await click(await button("Save the answers"))
  await says("Use letters and digits, a letter first.")
  expect(sent).toEqual([])
  await type('input[maxlength="40"][spellcheck="false"]', "mail")
  expect(
    [...document.querySelectorAll<HTMLElement>('[role="radio"]')].filter((r) => labelOf(r) === "Make it a setting"),
  ).toHaveLength(1)
  await click(await radio("Replace it", 1))
  await click(await button("Save the answers"))
  await until(() => sent.length === 1, "the answers")
  expect(sent[0]?.body).toEqual({
    answers: [
      { file: finds[0]?.file, kind: "mail", line: 4, text: "ada@mail.example", do: "setting", setting: "mail" },
      { file: finds[1]?.file, kind: "secret", line: 9, text: "k1", do: "replace" },
    ],
  })
})

test("a run that needs one of its texts asks which one may be public", async () => {
  const sent = await open(SHARE, {
    "/packs/share/sh1": share({
      keep: ["Naples"],
      mattered: [{ function: "pizza#find", texts: ["Margherita", "Main street"], why: "it went another way" }],
      ready: false,
      stayed: ["open"],
    }),
    "PUT /packs/share/sh1": share(),
  })
  await says("This becomes public")
  await says("open")
  await click(await until(() => document.querySelector<HTMLElement>('[role="checkbox"]'), "a tick"))
  await click(await button("These may be public"))
  await until(() => sent.length === 1, "the yes")
  expect(sent[0]?.body).toEqual({ keep: ["Naples", "Margherita"] })
})

test("a function is tried from the page, and an answer can be taken back", async () => {
  const answer = { do: "replace" as const, file: "index.ts", kind: "contact", text: "Ada" }
  const sent = await open(SHARE, {
    "/packs/share/sh1": share({
      answers: [answer],
      missing: ["pizza#find"],
      ready: false,
      tried: [{ error: "The app is closed.", function: "pizza#find" }],
    }),
    "PUT /packs/share/sh1": share(),
  })
  await says("The app is closed.")
  await type('input[dir="ltr"]', "[1]")
  await click(await until(() => named("Try pizza#find now"), "try"))
  await says("This is no JSON object.")
  expect(sent).toEqual([])
  await type('input[dir="ltr"]', '{"city":"Naples"}')
  await click(await until(() => named("Try pizza#find now"), "try"))
  await until(() => sent.length === 1, "the try")
  expect(sent[0]?.body).toEqual({ try: [{ function: "pizza#find", params: { city: "Naples" } }] })
  await click(await until(() => named("Decide again: Ada"), "again"))
  await until(() => sent.length === 2, "the answer")
  expect(sent[1]?.body).toEqual({ answers: [{ ...answer, do: "ask" }] })
})

test("a share that is worked on says so, and code of a private source is named", async () => {
  await open(SHARE, { "/packs/share/sh1": share({ private: "Family", ready: false, working: true }) })
  await says("Popcan tries it, takes out what is private and checks it.")
  await says("This code came from Family, which is private.")
  expect(byText("button", "Send")?.hasAttribute("disabled")).toBe(true)
})

test("the agreement comes before the sending, and the last press is on the other site", async () => {
  let compare: string | undefined
  const sent = await open(SHARE, {
    "/packs/share/sh1": () => share(compare ? { compare } : { agree: "You keep your rights." }),
    "POST /packs/share/sh1/send": () => {
      compare = "https://git.example/compare"
      return share({ compare })
    },
  })
  await says("Tick this first if you agree.")
  expect(byText("button", "Send")?.hasAttribute("disabled")).toBe(true)
  await click(await until(() => document.querySelector<HTMLElement>('[role="checkbox"]'), "the tick"))
  await click(await button("Send"))
  await says("Open the page and press Create")
  expect(sent[0]?.body).toEqual({ agreed: true, digest: "d1" })
  expect(document.querySelector('a[href="https://git.example/compare"]')).not.toBeNull()
})

test("a share without a copy of the source asks for one, and shows its key", async () => {
  let fork = { address: "", login: "", publicKey: "", source: "community" }
  const sent = await open(SHARE, {
    "/packs/share/sh1": () => share({ fork }),
    "PUT /packs/sources/community/fork": () => {
      fork = {
        address: "https://git.example/me/packs",
        login: "me",
        publicKey: "ssh-ed25519 BBBB",
        source: "community",
      }
      return fork
    },
  })
  await says("Your copy of the source")
  await type('input[inputmode="url"]', "https://git.example/me/packs")
  await type('input[maxlength="39"]', "me")
  await click(await button("Use this copy"))
  await says("ssh-ed25519 BBBB")
  expect(sent[0]?.body).toEqual({ address: "https://git.example/me/packs", login: "me" })
})

test("what is missing or wrong is said with the way to the skill", async () => {
  await open(SHARE, {
    "/packs/share/sh1": share({
      missing: ["orderAgain"],
      ready: false,
      problems: [{ code: "x", file: "index.ts", line: 2, text: "say what it pays" }],
    }),
  })
  await says("Not tried yet")
  await says("index.ts, line 2: say what it pays")
  expect(named("Open the skill", "a")?.getAttribute("href")).toBe("/skills/pizza")
})

test("the help for authors begins with an agent and names the check", async () => {
  await open("/apps/packs/write", {})
  await says("What a pack has to keep to")
  expect(named("Begin with an agent", "a")?.getAttribute("href")).toContain("/?prompt=")
  expect(has("popcan pack check")).toBe(true)
})
