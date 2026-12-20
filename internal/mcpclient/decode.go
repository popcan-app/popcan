package mcpclient

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxTools       = 128
	MaxDescription = 2000
	MaxSchemaBytes = 64 << 10
	maxTitle       = 120
)

var toolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func ValidToolName(s string) bool { return toolName.MatchString(s) }

type Tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	Hash        string          `json:"-"`
}

var openObject = json.RawMessage(`{"type":"object","properties":{}}`)

func CleanTools(in []*sdk.Tool) []Tool {
	out := make([]Tool, 0, min(len(in), MaxTools))
	seen := map[string]bool{}
	for _, t := range in {
		if t == nil || !toolName.MatchString(t.Name) || seen[t.Name] {
			continue
		}
		seen[t.Name] = true
		out = append(out, cleanTool(t))
		if len(out) == MaxTools {
			break
		}
	}
	slices.SortFunc(out, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func cleanTool(t *sdk.Tool) Tool {
	out := Tool{Name: t.Name, Title: textcap.Line(t.Title, maxTitle), Description: textcap.Clean(t.Description, MaxDescription), Schema: openObject}
	if t.InputSchema != nil {
		if b, err := json.Marshal(t.InputSchema); err == nil && len(b) <= MaxSchemaBytes {
			var m map[string]any
			if json.Unmarshal(b, &m) == nil && m != nil {
				if c, err := json.Marshal(m); err == nil {
					out.Schema = c
				}
			}
		}
	}
	out.Hash = Hash(out)
	return out
}

func Hash(t Tool) string {
	h := sha256.New()
	for _, part := range []string{t.Name, t.Title, t.Description, string(t.Schema)} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func CleanResult(r *sdk.CallToolResult) (text string, failed bool) {
	if r == nil {
		return "", true
	}
	var b strings.Builder
	add := func(s string) {
		sep := ""
		if b.Len() > 0 {
			sep = "\n\n"
		}
		room := MaxResult - b.Len() - len(sep)
		if room <= 0 {
			return
		}
		b.WriteString(sep)
		b.WriteString(s[:min(len(s), room)])
	}
	left := 0
	for _, c := range r.Content {
		switch x := c.(type) {
		case *sdk.TextContent:
			add(x.Text)
		case *sdk.EmbeddedResource:
			if x.Resource != nil && x.Resource.Text != "" && len(x.Resource.Blob) == 0 {
				add("[resource " + textcap.Line(x.Resource.URI, 300) + "]\n" + x.Resource.Text)
			} else {
				left++
			}
		case *sdk.ResourceLink:
			add("[link " + textcap.Line(x.URI, 300) + "] " + textcap.Line(x.Name, 200))
		default:
			left++
		}
	}
	if b.Len() == 0 && r.StructuredContent != nil {
		if j, err := json.Marshal(r.StructuredContent); err == nil {
			add(string(j))
		}
	}
	if left > 0 {
		add("[parts that are not text were left out]")
	}
	return textcap.Clean(b.String(), MaxResult), r.IsError
}

func DecodeTools(raw []byte) ([]Tool, error) {
	if len(raw) > MaxListBytes {
		return nil, ErrTooLarge
	}
	var r sdk.ListToolsResult
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, ErrAnswer
	}
	return CleanTools(r.Tools), nil
}

func DecodeResult(raw []byte) (string, bool, error) {
	if len(raw) > MaxResult+64<<10 {
		return "", false, ErrTooLarge
	}
	var r sdk.CallToolResult
	if err := json.Unmarshal(raw, &r); err != nil {
		return "", false, ErrAnswer
	}
	text, failed := CleanResult(&r)
	return text, failed, nil
}
