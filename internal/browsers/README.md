# browsers

Opens and closes the Chromium window of a device's display through the device API (`browser.open`, `browser.close`) and keeps the windows Popcan opened alive: when the device reports `browser.closed` with `reason:"gone"` (the user closed it, Chromium restarted or crashed, as after `device.locale`), the window is opened again at the URL Popcan opened it with.

## Guarantees

- `OpenWindow` takes only absolute `http` and `https` URLs of at most 2048 bytes without user info, spaces, controls or non-ASCII bytes (`agenttools.ValidNavigateURL`, `about:blank` refused) and displays 0–2^20; anything else is `deviceapi.ErrInvalid` before the device is asked.
- Only windows opened through `OpenWindow` are remembered: one URL per device and display, in memory, for at most `MaxDevices` devices (default 64) and `MaxDisplays` displays per device (default 16). Beyond the caps the window still opens and `OpenWindow` reports it as not watched.
- `browser.closed` events are decoded in `deviceapi` (`DecodeBrowserClosed`, 4 KiB, known reasons only); malformed ones are dropped. `closed` (after `browser.close` or `display.remove`) forgets the window, `CloseWindow` forgets it before it asks the device.
- A gone window is reopened with `browser.open` on the same display, `newWindow:false`, at most 3 times per window within a minute of the injected clock (`MaxReopens`, `ReopenWindow`); past that, or when the reopen fails, the window is forgotten and a warning with the device id and display (never the URL) is logged.
- A device's windows are forgotten when its subscription ends (stop, delete, a vanished container, server shutdown) and on `fleet.reconnected`, since events in between are lost. Nothing survives a restart of the server.
- One subscription and one goroutine per watched device, started by the first `OpenWindow`; events of one device are handled in order, each behind `recover`. `Close` ends them all and waits.

## Tests

`go test ./internal/browsers/` runs against `devices/fake` and the fake device's browser windows: hostile URLs and displays, reopening, the reopen limit with a moved clock, closed and foreign windows, malformed events, stop and delete, and the caps.
