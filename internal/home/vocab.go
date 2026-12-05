package home

var icons = []string{"bell", "bot", "calendar", "camera", "cart", "chart", "clock", "code", "globe", "hard-drive", "heart", "key-round", "layout-grid", "list-checks", "mail", "newspaper", "package", "play", "smartphone", "sparkles", "star", "trophy", "wallet", "zap"}

var links = []string{"/achievements", "/backups", "/calendar", "/contacts", "/inbox", "/settings", "/stash", "/support", "/wallet"}

func Icons() []string { return append([]string(nil), icons...) }

func Links() []string { return append([]string(nil), links...) }
