package home

import "github.com/popcan-app/popcan/internal/widgetdef"

var icons = []string{"bell", "bot", "calendar", "camera", "cart", "chart", "clock", "code", "globe", "hard-drive", "heart", "key-round", "layout-grid", "list-checks", "mail", "newspaper", "package", "play", "smartphone", "sparkles", "star", "trophy", "wallet", "zap"}

var links = widgetdef.Pages

func Icons() []string { return append([]string(nil), icons...) }

func Links() []string { return append([]string(nil), links...) }
