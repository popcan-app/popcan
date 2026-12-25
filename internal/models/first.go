package models

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/modelhttp"
)

var (
	gptChat    = regexp.MustCompile(`^gpt-(\d{1,4})(?:\.(\d{1,4}))?$`)
	geminiChat = regexp.MustCompile(`^gemini-(\d{1,4})(?:\.(\d{1,4}))?-(flash|pro)$`)
)

func number(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// newest is the id with the highest version among those re takes, whose groups are its major and minor number.
func newest(list []string, re *regexp.Regexp, takes func(groups []string) bool) string {
	best, major, minor := "", -1, -1
	for _, id := range list {
		g := re.FindStringSubmatch(id)
		if g == nil || takes != nil && !takes(g) {
			continue
		}
		if c := cmp.Or(cmp.Compare(number(g[1]), major), cmp.Compare(number(g[2]), minor)); c > 0 {
			best, major, minor = id, number(g[1]), number(g[2])
		}
	}
	return best
}

// FirstModel takes the newest GPT without an addition to its name. A server that copies OpenAI's API has to list
// one model alone, since nothing says what its models are for.
func (o *OpenAI) FirstModel(ctx context.Context) (string, error) {
	r, err := o.request("/models", "", nil, maxTextAnswer, true)
	if err != nil {
		return "", err
	}
	b, err := modelhttp.Get(ctx, client(o.HTTP, o.BaseURL), r, o.Backoff)
	if err != nil {
		return "", agent.ProviderError(err)
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &out) != nil {
		return "", agent.ErrResponse
	}
	if o.Compatible {
		if len(out.Data) != 1 {
			return "", agent.ErrPickModel
		}
		return out.Data[0].ID, nil
	}
	list := make([]string, 0, len(out.Data))
	for _, m := range out.Data {
		list = append(list, m.ID)
	}
	if id := newest(list, gptChat, nil); id != "" {
		return id, nil
	}
	return "", agent.ErrPickModel
}

// FirstModel takes the newest Flash, which also a key without billing opens, else the newest Pro.
func (g *Gemini) FirstModel(ctx context.Context) (string, error) {
	r, err := g.request("", "", nil, maxTextAnswer, true)
	if err != nil {
		return "", err
	}
	r.URL = cmp.Or(strings.TrimRight(g.BaseURL, "/"), GeminiURL) + "/models?pageSize=1000"
	b, err := modelhttp.Get(ctx, client(g.HTTP, g.BaseURL), r, g.Backoff)
	if err != nil {
		return "", geminiKey(err)
	}
	var out struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &out) != nil {
		return "", agent.ErrResponse
	}
	list := make([]string, 0, len(out.Models))
	for _, m := range out.Models {
		list = append(list, strings.TrimPrefix(m.Name, "models/"))
	}
	for _, kind := range []string{"flash", "pro"} {
		if id := newest(list, geminiChat, func(g []string) bool { return g[3] == kind }); id != "" {
			return id, nil
		}
	}
	return "", agent.ErrPickModel
}

// geminiKey: Google answers 400 to a key it does not know, and nothing else in this request can be wrong.
func geminiKey(err error) error {
	if err = agent.ProviderError(err); err == agent.ErrRequest { //nolint:errorlint // ProviderError returns it bare
		return agent.ErrAuth
	}
	return err
}
