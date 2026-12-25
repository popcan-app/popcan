package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/spokencode"
)

type word struct {
	Text  string  `json:"text"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Conf  float64 `json:"conf"`
}

type clip struct {
	Run *struct {
		Engine   string  `json:"engine"`
		Lang     string  `json:"lang"`
		LoadWall float64 `json:"loadWall"`
		LoadCPU  float64 `json:"loadCpu"`
		Peak     float64 `json:"peakMiB"`
		Base     float64 `json:"baseMiB"`
		Disk     float64 `json:"diskMiB"`
	} `json:"run"`
	File    string  `json:"file"`
	Lang    string  `json:"lang"`
	Code    string  `json:"code"`
	Times   int     `json:"times"`
	Voice   string  `json:"voice"`
	Style   string  `json:"style"`
	Channel string  `json:"channel"`
	Begins  float64 `json:"begins"`
	Ends    float64 `json:"ends"`
	Seconds float64 `json:"seconds"`
	CPU     float64 `json:"cpu"`
	Wall    float64 `json:"wall"`
	Words   []word  `json:"words"`
	Heard   []struct {
		At   float64 `json:"at"`
		Took float64 `json:"took"`
		Text string  `json:"text"`
	} `json:"heard"`
}

type tally struct {
	clips, right, twice, sure, wrong int
	spoken, errors                   int
	seconds, cpu                     float64
	delays                           []float64
}

func (t *tally) add(c clip) spokencode.Reading {
	words := make([]spokencode.Word, len(c.Words))
	for i, w := range c.Words {
		words[i] = spokencode.Word{Text: w.Text, Start: seconds(w.Start), End: seconds(w.End), Confidence: w.Conf}
	}
	got := spokencode.Read(c.Lang, words, len(c.Code))
	t.clips++
	t.seconds += c.Seconds
	t.cpu += c.CPU
	t.spoken += len(c.Code) * c.Times
	t.errors += distance(strings.Repeat(c.Code, c.Times), spokencode.Digits(c.Lang, words))
	if c.Times > 1 {
		t.twice++
	}
	if got.Code == c.Code {
		t.right++
	}
	if got.Sure && got.Code == c.Code {
		t.sure++
	}
	if got.Sure && got.Code != c.Code {
		t.wrong++
	}
	for _, h := range c.Heard {
		if h.At < c.Begins {
			continue
		}
		var said []spokencode.Word
		for text := range strings.FieldsSeq(h.Text) {
			said = append(said, spokencode.Word{Text: text, Confidence: 1})
		}
		if spokencode.Read(c.Lang, said, len(c.Code)).Code == c.Code {
			t.delays = append(t.delays, h.At-c.Ends+h.Took)
			break
		}
	}
	return got
}

func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			cost := diagonal
			if a[i] != b[j] {
				cost++
			}
			diagonal = row[j+1]
			row[j+1] = min(cost, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)]
}

func percent(n, of int) string {
	if of == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f", 100*float64(n)/float64(of))
}

func median(v []float64) string {
	if len(v) == 0 {
		return "-"
	}
	slices.Sort(v)
	return fmt.Sprintf("%.2f", v[len(v)/2])
}

const maxLine = 4 << 20

func score(in io.Reader, out io.Writer, misses bool) error {
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, maxLine)
	var head clip
	var all tally
	voices := map[string]*tally{}
	channels := map[string]*tally{"clean": {}, "noisy": {}, "bad": {}}
	for lines.Scan() {
		var c clip
		if err := json.Unmarshal(lines.Bytes(), &c); err != nil {
			return err
		}
		if c.Run != nil {
			head = c
			continue
		}
		got := all.add(c)
		if by := channels[c.Channel]; by != nil {
			by.add(c)
		}
		if voices[c.Voice] == nil {
			voices[c.Voice] = &tally{}
		}
		if c.Channel != "bad" {
			voices[c.Voice].add(c)
		}
		if misses && got.Code != c.Code {
			var said []string
			for _, w := range c.Words {
				said = append(said, w.Text)
			}
			fmt.Fprintf(out, "  %s %s %s %s x%d code %s read %q sure %t: %s\n", c.File, c.Voice, c.Style, c.Channel, c.Times, c.Code, got.Code, got.Sure, strings.Join(said, " "))
		}
	}
	if err := lines.Err(); err != nil {
		return err
	}
	if head.Run == nil || all.clips == 0 {
		return errors.New("no run in the file")
	}
	r := head.Run
	if misses {
		for _, name := range slices.Sorted(maps.Keys(voices)) {
			fmt.Fprintf(out, "  %s, clean and noisy: %d of %d codes right\n", name, voices[name].right, voices[name].clips)
		}
	}
	fmt.Fprintf(out, "| %s | %s | %d | %s | %s | %s / %s / %s | %s | %d | %s | %.3f | %.1f | %.0f | %.0f |\n",
		r.Engine, r.Lang, all.clips, percent(max(0, all.spoken-all.errors), all.spoken), percent(all.right, all.clips),
		percent(channels["clean"].right, channels["clean"].clips), percent(channels["noisy"].right, channels["noisy"].clips),
		percent(channels["bad"].right, channels["bad"].clips),
		percent(all.sure, all.twice), all.wrong, median(all.delays), all.cpu/all.seconds, r.LoadCPU, r.Peak-r.Base, r.Disk)
	return nil
}

func main() {
	files := os.Args[1:]
	misses := len(files) > 0 && files[0] == "-misses"
	if misses {
		files = files[1:]
	}
	fmt.Fprintln(os.Stdout, "| Engine | Language | Codes | Digits right, % | Codes right, % | Clean / noisy / bad, % | Sure of those said twice, % | Sure and wrong | First full code, s after it was said | CPU s per s of sound | CPU s to load | Memory, MiB | Unpacked, MiB |")
	fmt.Fprintln(os.Stdout, "| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	for _, name := range files {
		f, err := os.Open(name)
		if err == nil {
			err = score(f, os.Stdout, misses)
			_ = f.Close()
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, name+":", err)
			os.Exit(1) //nolint:forbidigo // a program of its own, like those in cmd/
		}
	}
}
