package webdav

import (
	"strings"
	"testing"
)

func FuzzList(f *testing.F) {
	f.Add(`<d:multistatus xmlns:d="DAV:"><d:response><d:href>/dav/a%20b/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`)
	f.Add(`<!DOCTYPE x [<!ENTITY a "b">]><d:multistatus xmlns:d="DAV:"><d:response><d:href>/dav/&a;</d:href></d:response></d:multistatus>`)
	f.Add(`<d:multistatus xmlns:d="DAV:"><d:response><d:href>http://x/dav/..%2f..</d:href></d:response></d:multistatus>`)
	f.Fuzz(func(t *testing.T, in string) {
		var m multi
		if parse(strings.NewReader(in), &m) != nil {
			return
		}
		for _, x := range m.items("/dav/") {
			if x.name == "" || x.name == "." || x.name == ".." || strings.ContainsAny(x.name, "/\x00") || !x.folder && x.size < 0 {
				t.Errorf("%+v", x)
			}
		}
	})
}
