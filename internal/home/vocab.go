package home

var icons = []string{"bell", "bot", "calendar", "hard-drive", "key-round", "layout-grid", "list-checks", "newspaper", "package", "smartphone", "star", "trophy", "wallet"}

var links = []string{"/achievements", "/backups", "/calendar", "/contacts", "/inbox", "/settings", "/stash", "/support", "/wallet"}

func Icons() []string { return append([]string(nil), icons...) }

func Links() []string { return append([]string(nil), links...) }
