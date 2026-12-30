package compose_test

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
)

func TestAReplacedPasswordIsNotTold(t *testing.T) {
	t.Parallel()
	const over = "services:\n  web:\n    environment:\n      ADMIN_PASSWORD: ${PASSWORD}\n      LEVEL: info\nx-popcan:\n  version: 1\n  secrets:\n    PASSWORD: {make: password}\n"
	for name, env := range map[string]string{
		"map":  "      ADMIN_PASSWORD: casaos-first\n      LEVEL: debug\n",
		"list": "      - ADMIN_PASSWORD=casaos-first\n      - LEVEL=debug\n",
	} {
		file := "services:\n  web:\n    image: example.org/web:1\n    environment:\n" + env + "x-casaos:\n  title: Web\n  tips:\n    before_install:\n      en_US: Sign in with admin and casaos-first.\n"
		got := string(compose.Told([]byte(file), []byte(over), false))
		if strings.Contains(got, "casaos-first") || !strings.Contains(got, "${PASSWORD}") || !strings.Contains(got, "debug") || !strings.Contains(got, "title: Web") {
			t.Errorf("%s: %s", name, got)
		}
		if got := string(compose.Told([]byte(file), nil, true)); got != file {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := compose.Told([]byte("a: [b"), nil, false); string(got) != "a: [b" {
		t.Error(string(got))
	}
}
