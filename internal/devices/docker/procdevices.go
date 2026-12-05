package docker

import (
	"bufio"
	"io"
	"strconv"
	"strings"
)

func binderMajor(r io.Reader) (int, bool) {
	sc := bufio.NewScanner(io.LimitReader(r, 64<<10))
	char := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch line {
		case "Character devices:":
			char = true
			continue
		case "Block devices:":
			char = false
			continue
		}
		f := strings.Fields(line)
		if !char || len(f) != 2 || f[1] != "binder" {
			continue
		}
		n, err := strconv.Atoi(f[0])
		if err == nil && n > 0 && n < 4096 {
			return n, true
		}
	}
	return 0, false
}
