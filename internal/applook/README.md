# applook

The look of an app for the Wallet: its launcher icon, stored as an asset, and one colour. `popcan server` wires it into `wallet.SetLooker`, so a Wallet item with a `package` shows its app's icon and colour unless the agent gave a `logo` or `color` of its own (DECISIONS 106).

- `Look(device, package)` asks the item's device first, then up to three other running devices, for `apps.icon` and, when the device has the `appColors` feature, `apps.colors` (the colours the app declares in its own theme and its adaptive icon's background). The icon is saved through `assets.Save` under the owner `wallet:apps` (content-addressed, so every card of one app shares one asset) and its dominant colours read by `assets.Colors`. Looks are cached per package for an hour, at most 256.
- `Pick(declared, icon)`: the first declared colour (primary, accent, adaptive icon background) that is neither near white, near black nor grey (HSL lightness 0.08 to 0.92, saturation at least 0.2), else the first such icon colour that covers at least 5% of the icon, else the first declared colour, else the icon's largest. `from` says `theme` or `icon`. Text colour is chosen in the panel (`paintInk` of the label kit) for contrast.
- Errors: `ErrNoApp` when no device answered; device and asset errors otherwise. The Wallet keeps the item as it was and tries again on its daily refresh.
