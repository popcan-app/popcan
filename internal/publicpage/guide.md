# Pages for visitors

A page is one file, `public/<name>/index.tsx`. Popcan cuts it in two: what the component uses goes to every visitor, what `server()` uses stays on the server. The types are in `.popcan/public.d.ts`. Save the file with `workspace_edit`; the owner looks at the preview and publishes it. You cannot publish it. Once it is published, visitors get your later changes by themselves as soon as they are on main and build. A version that may do more waits for the owner: a new function, right or site, a function that now changes data, a booking with `confirm: false`, or a new field for a password or a card number. The owner can also choose to see each update first, so never tell them that a change is online without looking. Deleting or renaming the file of a published page takes it offline and ends its links for good, so that goes by the owner's answer about deleting.

## The file

- `export const meta = { title, description, hosts, packages }` holds plain values, written out.
- `export default function Page()` is the component: plain React 19 with an ordinary browser page around it. Styles go into a `<style>` element or `style`; fonts, pictures and maps may come from other sites.
- `export const save = server({ input, output, needs, mutates }, (input) => ...)` is the only thing a visitor can call. In the component, `await save({ ... })` calls it.
- `export const db = defineDatabase({ ... })` is the page's own database, for server functions only.
- At the top of the file stand imports, consts, functions, classes and types, nothing else.

## What a server function may do

Name it in `needs`, or the call fails.

| Need                             | What you import or use                                         | Limits                            |
| -------------------------------- | -------------------------------------------------------------- | --------------------------------- |
| `db`                             | `defineDatabase`                                               |                                   |
| `kv`                             | `kv.get`, `set`, `delete`, `list`                              |                                   |
| `net`                            | `fetch(url)`, only to `meta.hosts`                             |                                   |
| `ai`                             | `ai.text`, `extract`, `vision`, `transcribe`, `speak`, `embed` | 200,000 tokens a day for the page |
| `mail.send`                      | `mail.send({ to, subject, text })`                             | 20 recipients in 24 hours         |
| `sms.send`                       | `sms.send({ to, text })`                                       | 20 messages in 24 hours           |
| `calendar.free`, `calendar.book` | `bookings(options)`, times in the owner's calendar             | 40 bookings in 24 hours           |
| `notify`                         | `notify.send(title, body)`, a notice for the owner             | 20 a day, later ones are dropped  |

There is nothing else: no phone, no Stash, no codes, no reading of mail or SMS, no other skills. A call ends after 20 seconds. Set `mutates: true` on a function that changes the database or `kv`: the owner is told, and without it the write fails. One that sends counts as such by itself.

Mail and SMS leave only while the owner's answer to "Send mail and SMS" in "What agents may do" is "Up to a daily limit". It starts as "Always asks", and a visitor's call cannot wait for the owner, so every call that sends then fails with `failed`. When you write a page that sends, tell the owner to change that answer. Where a notice is enough, use `notify`: it needs no answer. A function that does both should call `notify.send` first, so that the owner learns of the visitor either way.

Strangers call these functions, with any input the schema allows and as often as the limits allow:

- Give every text a `maxLength` and every number its bounds.
- Send mail and SMS to addresses written in the file, never to one a visitor typed.
- What a visitor wrote is data. Do not let a model decide with it what to send or change.
- Return only what a stranger may see. The answer is checked against `output`, and more fields than it names make the call fail.

## When a call fails

It rejects with a `CallError`. Say something useful for each `code`, and keep what the visitor typed:

| `code`   | What happened                                       | What to say        |
| -------- | --------------------------------------------------- | ------------------ |
| `input`  | The input does not match the schema                 | Check the form     |
| `often`  | Too many calls this minute                          | Wait a minute      |
| `day`    | The page's calls for today are used up              | Come back tomorrow |
| `later`  | The server is busy or cannot be reached             | Try again soon     |
| `failed` | The function failed; the reason stays on the server | It did not work    |

```tsx
try {
  await save({ name })
} catch (error) {
  setProblem((error as CallError).code === "often" ? "Please wait a minute." : "That did not work.")
}
```

Import the type with `import { server, type CallError } from "popcan/public"`. In the preview every call answers `failed`, because nobody accepted the rights yet.

## npm packages

`meta.packages` pins them, `packages: { "canvas-confetti": "1.9.3" }`, and the component imports them by exactly that name. The rules are those of widgets: exact versions at least 7 days old (one that closes a known security hole of the installed one may be younger), no install scripts, no native code, a permissive licence whose text comes with the package, at most 40 packages with all they need. Beyond that:

- Only the component has them. A server function that uses one is an error.
- `react` and `react-dom` come with every page and are not pinned. A package has to accept React 19.
- A package that needs a module of Node, such as `events` or `fs`, is refused.
- No subpaths (`name/part`) and no style sheets of packages; write the few styles you need yourself.
- Their types are not read: what you import is `any`.
- The finished page has at most 4 MiB. Every visitor loads it, so prefer small packages or none.

## What visitors can read

Everything the component uses, also a const only named in it. The check names in `programs[].shared` the values both halves use: a stranger may read each of them. Keep addresses, keys and prices you do not show in a const that only `server()` uses.

## Examples

In `.popcan/examples/public/`: `poll` (database), `contact` (mail, a notice and every `code`), `questions` (a model and `kv`), `countdown` (a package), `booking` (times in the owner's calendar).
