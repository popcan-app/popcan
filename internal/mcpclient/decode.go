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

// Tool is what a server says about one of its tools, cleaned. Hash pins all of it.
type Tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	Hash        string          `json:"-"`
}

var openObject = json.RawMessage(`{"type":"object","properties":{}}`)

// CleanTools keeps tools with a name every model takes, once each, at most MaxTools, with capped words and schemas.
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

// Hash changes whenever a tool's name, title, description or schema does.
func Hash(t Tool) string {
	h := sha256.New()
	for _, part := range []string{t.Name, t.Title, t.Description, string(t.Schema)} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// CleanResult is the text of a tool's answer: text parts and text resources, capped. Pictures, sound and blobs are
// left out with a note, and structured content stands in when there is no text.
func CleanResult(r *sdk.CallToolResult) (text string, failed bool) {
	if r == nil {
		return "", true
	}
	var b strings.Builder
	add := func(s string) {
		if b.Len() >= MaxResult {
			return
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(s[:min(len(s), MaxResult-b.Len())])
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

// DecodeTools reads a tools/list result as the client would.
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

// DecodeResult reads a tools/call result as the client would.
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
