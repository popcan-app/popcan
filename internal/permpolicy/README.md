# permpolicy

Keeps the phone's permission policy (device protocol `permissions.policy.get`/`set`, feature `permissionPolicy`) equal to what the server wants, and records the owner's permission and special-access choices (stored under `fleet.PhoneID`).

## What it pushes

- `mode`: `all` or `off`. The phone's `grantPermissions` pref (`fleet.Prefs.Grants`) decides: `all`, `off`, or `default`, which follows the setting `apps.grantAll` (default on). The panel shows one switch for both, in Phone › What new apps may do, and sets the pref back to `default`.
- `special`: the setting `apps.grantSpecial`, a list of `exactAlarm`, `noHibernation` and `battery` (default all three).
- `exclude`: the setting `apps.grantExclude`, a list of permission groups never granted (default none).
- `apps`: the owner's levels from `app_permission_choices` (migration 00271), package to group to level. `Choose` writes one when the panel sets a level and deletes it on `default`. Rows that are not a valid package, group or level are skipped; at most 2000 packages.
- `access`: the owner's special-access choices from `app_access_choices` (same migration): `exactAlarm`, `hibernation`, `fullScreen`, `allFiles` (true or false) and `battery` (`unrestricted`, `optimized`, `restricted`). `ChooseAccess` writes the fields of a panel's `apps.access.set` that the policy keeps, and also `installUnknown`, `openLinks` and `links`, which never reach the device's policy and only record that the owner decided; overlay and background data are not recorded. Invalid rows are skipped; at most 2000 packages.
- `users` (only for phones with `appUsers`, then always there): the choices for copies in Android profiles. The tables keep them under the app's name as `deviceapi.FormatAppTarget` writes it (`com.example.shop@10`). A choice for the main app does not reach a copy. `Forget` drops the choices of a removed profile, since the phone may use its number again (DECISIONS 331).
- `version`: `p1-` and 24 hex digits of the SHA-256 of the rest, so the same policy always has the same version.

## Guarantees

- Only applies when the phone is connected and announces `permissionPolicy`; older images get nothing, and the panel shows nothing new for them.
- Every scan (every 30 s, and at once after a `Kick` or an `apps.grant*` setting) asks the phone for its version with one `permissions.policy.get` and sends the policy only when it differs. So a phone that lost its policy (a new container, a restored snapshot, the system app's data wiped, a reconnect between scans) gets it back within one scan, and a repeat changes nothing, so the device sends no `permissions.reconciled`.
- A choice is written to the database before the phone is asked, under a lock that a push also takes; when the device call fails, the previous choice is put back. So a push never carries a policy without a choice the device already applied, and the device never keeps a choice the database lacks. A failed write answers 500 and the device is not asked.
- The settings `apps.grantAll`, `apps.grantSpecial` and `apps.grantExclude` are owner only (`Owner: true`), and so is the device pref `grantPermissions` in `device-prefs-update` (the owner's session). Agents and MCP have no tool for these; per-app levels and special access stay on `devices.write` like the rest of an app's settings.

## Tests

`go test ./internal/permpolicy/` runs against `devices/fake` and the fake device's policy: the desired policy and its version (levels and access choices, invalid rows dropped), list parsing, one push for an unchanged policy, pushes after choices, settings and the device pref, a push to a connected phone that lost its policy and after a reconnect, none when it kept it, images without the feature, `Run` reacting to a setting, and choices rolled back when the device call fails.

## Declared media

A camera or microphone that an approved skill declares `disabled` for its app is pushed as a denied permission group (DECISIONS 150), unless the owner chose a level for it. That holds for the copies of the app too (`Options.Copies`), each with its own choice of the owner.
