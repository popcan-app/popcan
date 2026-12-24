How to write a widget. You send data, the kit decides how it looks: no coordinates, no fonts, no HTML. widget_preview draws a draft for the owner, widget_define saves it, widgets_schema has every field.

A widget is one card that answers one question at a glance.

- face: words, one picture, rows and up to two buttons. big is the answer itself ("Gate C12", "$412"), label says what it is, title is the answer in words, detail and note are small lines. Say how old the data is in note. Leave out what you do not know; never write "Unknown".
- code in face is always open and needs the layout code: a shop card, never a ticket.
- s, m and l inside face replace the words, rows or buttons in that size. Give s shorter words when the general ones are long.
- picture is the one main picture: figure (drawn from your numbers), icon, art, scene (weather, a box), photo (with the words on glass), images (one or two on half of the card), map or draw (up to 16 SVG paths on a 256 grid, face tones only). Icons are Phosphor names or Material Symbols as ms:name. No picture is fine.
- palette is a name (rust, blue, yellow, lavender, green, peach, mint, teal, plum, sand, rose, sky, rain, sunny, ice, lime, kraft, sea, berry, paper, white, snow, black, night) or color is the brand's #rrggbb. The kit makes the dark pair and keeps the text readable.
- blocks under the face, at most four; s and m show only the first one, l as many as fit: scroll, prompt, check, counter, choice, reveal, timer, steps, heatmap, split. Give a check, a counter or a choice an id.
- The server keeps what the owner ticks, counts and chooses, on every screen and also when you send the widget again: widgets_list has the values as they are now. Repeat the value you last wrote and the owner's stays; write another one and it wins. A new id starts anew, like water-2026-12-17.
- action is a skill function, slug#function. check sends it {id, done}, counter {delta, undo}, choice {chosen}, prompt {text}, a row or a button what its fields hold. When the function fails, the tap is taken back. check, counter and choice need no action. A function with the risk pays never runs from a tap: the owner is asked first.
- action "answer" on a choice or a prompt is for you: read answers in widgets_list. Nobody wakes you, so look when you are next asked.
- action "open:/wallet" on a row, a button or a scroll item opens a page of the panel: achievements, backups, calendar, contacts, inbox, settings, stash, support or wallet. Never a web address.
- action "open:page:docs/scan" opens a page a skill declares, by its name or its function's. Params such as "open:page:docs/scan?mode=qr" go only to a page that declares them with definePage({ params }), which needs a runner that speaks protocol 2; until then a link with params is refused when saved. At most 8 params, sorted by key, values of letters, digits, dots, dashes and underscores. A skill's widget opens only its own pages. When a function needs words, a choice or a picture first, open a page for it instead of running it from the widget; the answer's advice names such taps.
- action "state:..." is not for you: only widgets of modules, drawn by a render that calls useState, have such taps.
- fallback on a block is the text shown where the block cannot be drawn.
- Secrets: a card number, a ticket or a pickup code goes into reveal; it stays on the server until the owner taps. Never ask for a password, a PIN or a one-time code, it is refused. A prompt always says who gets the text.
- Pictures are asset:<sha256> from assets_save. Times are milliseconds since 1970.
- A refusal names the path, what was expected and what came. Fix that field and send the widget again.

A number with its history:

```json
{
  "title": "Electricity",
  "face": {
    "layout": "split",
    "palette": "green",
    "label": "Electricity today",
    "big": "8.4 kWh",
    "title": "Less than usual",
    "note": "Read at 18:00",
    "picture": { "kind": "figure", "figure": "bars", "label": "Use by hour", "values": [3, 2, 2, 4, 7, 9, 6, 5] },
    "s": { "title": "8.4 kWh" }
  }
}
```

A flight, the answer changes with the state:

```json
{
  "title": "Flight to Lisbon",
  "face": {
    "palette": "blue",
    "label": "LX 2084 to Lisbon",
    "big": "Gate C12",
    "title": "Boarding at 14:20",
    "detail": "was gate B59",
    "picture": { "kind": "figure", "figure": "flight", "label": "Not left yet", "value": 0 },
    "buttons": [{ "label": "Show the pass", "icon": "qr-code", "action": "flights#pass" }],
    "s": { "detail": "14:20" }
  }
}
```

A counter with undo:

```json
{
  "title": "Water",
  "face": {
    "palette": "sky",
    "label": "Water today",
    "picture": { "kind": "figure", "figure": "pills", "label": "Glasses today", "value": 4, "max": 8 }
  },
  "blocks": [
    {
      "type": "counter",
      "id": "water-2026-12-17",
      "label": "Glasses",
      "value": 4,
      "goal": 8,
      "fallback": "4 of 8 glasses"
    }
  ]
}
```

A list to tick off:

```json
{
  "title": "Groceries",
  "face": { "palette": "yellow", "title": "Groceries", "note": "For Saturday" },
  "blocks": [
    {
      "type": "check",
      "id": "groceries",
      "items": [
        { "id": "milk", "title": "Milk", "done": true },
        { "id": "bread", "title": "Bread" },
        { "id": "eggs", "title": "Eggs", "detail": "Two boxes" }
      ],
      "empty": "All bought"
    }
  ]
}
```

A parcel with a code behind a tap:

```json
{
  "title": "Parcel",
  "face": {
    "layout": "scene",
    "palette": "kraft",
    "label": "Parcel locker",
    "title": "Ready to pick up",
    "detail": "Until Friday 21:00",
    "picture": { "kind": "scene", "scene": "box", "stamp": "EX-114" }
  },
  "blocks": [{ "type": "reveal", "label": "Pickup code", "button": "Show code", "secret": { "text": "471 902" } }]
}
```

A note for you:

```json
{
  "title": "Notes",
  "face": { "palette": "lavender", "title": "What is on your mind?" },
  "blocks": [
    {
      "type": "prompt",
      "label": "New note",
      "placeholder": "Buy stamps",
      "button": "Save",
      "to": "Your notes",
      "maxLength": 500,
      "action": "answer"
    }
  ]
}
```

Who still owes for dinner:

```json
{
  "title": "Dinner",
  "face": { "palette": "rust", "label": "Dinner on Friday", "big": "$96" },
  "blocks": [
    {
      "type": "split",
      "label": "Dinner on Friday",
      "parts": [
        { "id": "ann", "label": "Ann", "value": 32, "text": "$32", "done": true },
        { "id": "ben", "label": "Ben", "value": 32, "text": "$32" },
        { "id": "me", "label": "Me", "value": 32, "text": "$32", "done": true }
      ]
    }
  ]
}
```

Deliveries as rows, with a street map you supply as lines from OpenStreetMap data:

```json
{
  "title": "Courier",
  "face": {
    "layout": "side",
    "palette": "paper",
    "label": "Courier",
    "big": "12 min",
    "title": "Two stops before you",
    "rows": [{ "title": "Order 1180", "value": "14:40", "icon": "package", "strong": true }],
    "picture": {
      "kind": "map",
      "source": "openstreetmap",
      "label": "The courier is two streets away",
      "streets": [
        { "width": 2, "line": [52.3702, 4.8952, 52.3716, 4.8991] },
        { "width": 1, "line": [52.3699, 4.8979, 52.3721, 4.896] }
      ],
      "route": [52.3702, 4.8952, 52.3709, 4.8971, 52.3716, 4.8991],
      "done": 0.4,
      "here": "moped",
      "end": "house"
    }
  }
}
```
