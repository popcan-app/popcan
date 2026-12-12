# permpolicy

Keeps each device's permission policy (device protocol `permissions.policy.get`/`set`, feature `permissionPolicy`) equal to what the server wants, and records the owner's choices of permission levels.

## What it pushes

- `mode`: `all` or `off`. The device's `grantPermissions` pref (`fleet.Prefs.Grants`) decides: `all`, `off`, or `default`, which follows the setting `apps.grantAll` (default on).
- `special`: the setting `apps.grantSpecial`, a list of `exactAlarm`, `noHibernation` and `battery` (default all three).
- `exclude`: the setting `apps.grantExclude`, a list of permission groups never granted (default none).
- `apps`: the owner's choices from `app_permission_choices` (migration 00271), package to group to level. `Choose` writes one when the panel sets a level and deletes it on `default`. Rows that are not a valid package, group or level are skipped; at most 2000 packages.
- `version`: `p1-` and 24 hex digits of the SHA-256 of the rest, so the same policy always has the same version.

## Guarantees

- Only devices that are connected and announce `permissionPolicy` are asked; others (older images) get nothing, and the panel shows nothing new for them.
- A push asks the device for its version first and sends the policy only when it differs, so a repeat changes nothing and the device sends no `permissions.reconciled`.
- The last version pushed is kept per device in memory. It is forgotten when the device disconnects (stop, restart, a new container, a restored snapshot, a server restart), so the next scan checks the device again. A scan every 30 s also notices a version that changed under it.
- `Kick(device)` (a choice, the device pref) and `Setting` (any `apps.grant*` setting) make the next scan run at once.
- MCP and agents have no way to change permissions: the only writer is the panel's `devices-apps-permissions-set` (`devices.write`).

## Tests

`go test ./internal/permpolicy/` runs against `devices/fake` and the fake device's policy: the desired policy and its version, list parsing, one push for an unchanged policy, pushes after choices, settings and the device pref, a repeat after a reconnect when the device lost its policy and none when it kept it, images without the feature, and `Run` reacting to a setting.
