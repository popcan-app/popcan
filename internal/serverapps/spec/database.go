package spec

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// servers are images of databases by the last part of their names. A longer name of the same program has it in it.
var servers = []struct{ part, kind string }{
	{"postgres", "postgres"}, {"postgis", "postgres"}, {"pgvector", "postgres"}, {"timescaledb", "postgres"}, {"mariadb", "mariadb"}, {"mysql", "mysql"}, {"mongo", "mongo"},
}

// aside are programs whose names have one of a database in them.
var aside = []string{"exporter", "backup", "admin", "express", "rest", "operator", "adminer", "client"}

// NamedAfterDatabase says whether an image is a program for a database, not one.
func NamedAfterDatabase(source string) bool {
	return slices.ContainsFunc(aside, func(s string) bool { return strings.Contains(path.Base(source), s) })
}

// DatabaseKind is the database Popcan knows an image by, "" for every other.
func DatabaseKind(source string) string {
	if NamedAfterDatabase(source) {
		return ""
	}
	for _, s := range servers {
		if strings.Contains(path.Base(source), s.part) {
			return s.kind
		}
	}
	return ""
}

var (
	number = regexp.MustCompile(`[0-9]+`)
	// An image with an addition to PostgreSQL counts the addition first: 2.17.2-pg16.
	postgresNumber = regexp.MustCompile(`pg([0-9]+)`)
)

func mainVersion(kind, tag string) string {
	if m := postgresNumber.FindStringSubmatch(tag); kind == "postgres" && m != nil {
		return m[1]
	}
	return number.FindString(tag)
}

// inMemory says that a database keeps nothing. Without a mount its data is kept too, see Plan.Keeping.
func inMemory(m Mount) bool {
	return m.Kind == FromMemory && slices.ContainsFunc([]string{"/var/lib/postgresql", "/var/lib/mysql", "/data"}, func(at string) bool {
		return m.Target == at || strings.HasPrefix(m.Target, at+"/")
	})
}

// otherData says that a service is a database whose next version may not open the data the one before wrote.
func otherData(o, n Service) bool {
	was, is := DatabaseKind(o.Image.Source), DatabaseKind(n.Image.Source)
	return was != "" && is != "" && !slices.ContainsFunc(o.Mounts, inMemory) &&
		(was != is || mainVersion(was, o.Image.Tag) != mainVersion(is, n.Image.Tag))
}
