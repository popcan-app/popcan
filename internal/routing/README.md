# routing

Pure rules for how device traffic leaves: DNS settings with resolver presets, WireGuard config parsing, and ordered
routing rules (app, device, domain, IP range, time of day) with first-match evaluation. A rule whose exit was removed
stays and is reported, so the owner can repair it.
