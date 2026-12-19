# mirror

Turns one display of the phone's accessibility tree into what the panel's screen reader view draws (DECISIONS 186): windows of the kinds `app`, `dialog`, `keyboard` and `system`, and elements with the roles, states and actions of the kit's `DeviceA11yMirror`. It never parses device output itself; `internal/deviceapi` decodes and caps that first.

- `FromTree` builds from `ui.tree` (elements named by `ref`), `Bridge` from a `ui.subscribe` stream (`Snapshot`, `Delta`, which says false on a gap in `seq`, `Screen`); both meet in one builder.
- Roles: `RoleOf` maps the device's role, class and semantics to `button`, `link`, `checkbox`, `switch`, `radio`, `slider`, `progressbar`, `textbox`, `tab`, `heading`, `text`, `image`, `list`, `listitem`, `tablist`, `pane` or `group`; nodes that mean nothing (unnamed groups, texts and images, invisible nodes) are left out and their children lifted. Names come from `NameOf`, a leaf without one takes its children's text.
- The main app window is the largest application window, the others are dialogs; windows are ordered app, dialogs, keyboard, system, and windows of other types (dividers, magnifier) are dropped. App names come from the caller's `Labels`.
- Text goes through `textcap.Line` (control and bidi characters dropped, names 500 runes, values 4000). A password field keeps its label and length and never its text, even from an image that still sends it. At most `MaxNodes` (1500) elements per screen.
- An application window of an app the caller's `Excluded` names gives an empty screen with `Paused: "excluded"` and the package, and so does a snapshot the phone paused.
- `Screen.Find` and `Same` are the guard of an act: the element must still have the role and name the panel showed.
- `Node.Key` names an element across screens and app updates for fixes and guesses (DECISIONS 189): `v:<view id>`, else `t:<role>:<name>`, else `b:<bounds>`, with `#n` for repeats in one window. `Origin` is `guessed` or `synthetic` when a model named or found the element; `Window.Package` is the app.
