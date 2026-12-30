package engine

import (
	"bufio"
	"bytes"
	"testing"
)

func FuzzAnswers(f *testing.F) {
	f.Add([]byte("J\x0f\x00\x00\x00{\"type\":\"done\"}"))
	f.Add([]byte("{\"rate\":22050}\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if a, err := read(bufio.NewReader(bytes.NewReader(b))); err != nil && a != (answer{}) {
			t.Fatal(a, err)
		}
		_, _ = line(bufio.NewReaderSize(bytes.NewReader(b), maxLine))
	})
}
