package devicesapi

import (
	"context"
	"net/http"
	"strings"
	"unicode"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

const lookBack = 200

// wordBefore counts the characters "delete word" takes: the spaces right before the cursor and the word before them.
func wordBefore(before string) int {
	r := []rune(before)
	i := len(r)
	for i > 0 && unicode.IsSpace(r[i-1]) {
		i--
	}
	for i > 0 && !unicode.IsSpace(r[i-1]) {
		i--
	}
	return len(r) - i
}

// spaced puts a space between dictated words and the text before them, unless the text ends in a space or a line, or
// the words start with punctuation that sticks to the word before.
func spaced(before, text string) string {
	if before == "" || text == "" {
		return text
	}
	last := []rune(before)[len([]rune(before))-1]
	first := []rune(text)[0]
	if unicode.IsSpace(last) || unicode.IsSpace(first) || strings.ContainsRune(".,;:!?)]}'\"…", first) || strings.ContainsRune("([{", last) {
		return text
	}
	return " " + text
}

func (h *Handler) registerDictation(s *api.Server) {
	api.Register(s, op("devices-input-dictate", http.MethodPost, "/api/v1/device/text/dictate", "Edit the focused field the way dictation does: type, delete the last word, start a new line or send", scopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				Action  string `json:"action" enum:"type,deleteWord,newLine,send"`
				Text    string `json:"text,omitempty" maxLength:"4000" doc:"For type: the words; a space goes before them when the text before the cursor needs one"`
				Display int    `json:"display,omitempty" minimum:"0" doc:"Where a program's text goes, the main screen without it. The owner's goes to the app that has the keyboard"`
			}
		},
		) (*Empty, error) {
			return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				switch in.Body.Action {
				case "type":
					text := strings.TrimSpace(in.Body.Text)
					if text == "" {
						return deviceapi.ErrInvalid
					}
					if t, err := c.ImeText(ctx, lookBack); err == nil {
						text = spaced(t.BeforeCursor(), text)
					}
					return c.Commit(ctx, in.Body.Display, text)
				case "deleteWord":
					t, err := c.ImeText(ctx, lookBack)
					if err != nil {
						return err
					}
					if n := wordBefore(t.BeforeCursor()); n > 0 {
						return c.ImeDelete(ctx, in.Body.Display, n)
					}
					return nil
				case "newLine":
					return c.Commit(ctx, in.Body.Display, "\n")
				}
				return c.ImeAction(ctx, in.Body.Display)
			})
		})
}
