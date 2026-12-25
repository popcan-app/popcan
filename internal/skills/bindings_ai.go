package skills

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxAICalls    = 50
	MaxAIDrawings = 10
	MaxAITokens   = 400_000
	aiFixtures    = "fixtures/ai.json"
	maxAISide     = 1568
	maxVectors    = 3 << 20
)

type aiStore interface {
	Read(ctx context.Context, id string) (assets.Asset, []byte, error)
	Save(ctx context.Context, owner string, data []byte) (assets.Asset, error)
}

// aiRun is one run's use of models.
type aiRun struct {
	svc    ai.Service
	store  aiStore
	caller ai.Caller
	owner  string
	// share counts tokens where several runs share them, and refuses the next call with 0 once they are used up.
	share func(tokens int64) error

	mu       sync.Mutex
	calls    int
	drawings int
	tokens   int64
}

func (r *aiRun) begin(draws bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.svc == nil:
		return toolErr(agenttools.ErrUnavailable)
	case r.calls >= MaxAICalls:
		return fmt.Errorf("%w: ai calls per run (at most %d)", scripthost.ErrTooLarge, MaxAICalls)
	case draws && r.drawings >= MaxAIDrawings:
		return fmt.Errorf("%w: ai.image calls per run (at most %d)", scripthost.ErrTooLarge, MaxAIDrawings)
	case r.tokens >= MaxAITokens:
		return fmt.Errorf("%w: ai tokens per run (at most %d)", scripthost.ErrTooLarge, MaxAITokens)
	}
	if r.share != nil {
		if err := r.share(0); err != nil {
			return err
		}
	}
	r.calls++
	if draws {
		r.drawings++
	}
	return nil
}

func (r *aiRun) spent(n int64) {
	r.mu.Lock()
	r.tokens += n
	r.mu.Unlock()
	if r.share != nil {
		_ = r.share(n)
	}
}

func aiErr(err error) error {
	if err == nil || errors.Is(err, scripthost.ErrScript) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	for _, k := range ai.Public {
		if errors.Is(err, k) {
			return withCause(fmt.Errorf("%w: %s", scripthost.ErrScript, errtext.Of(k)), err)
		}
	}
	return toolErr(err)
}

type aiArgs struct {
	Role         string          `json:"role"`
	Prompt       string          `json:"prompt"`
	System       string          `json:"system"`
	Input        string          `json:"input"`
	Instructions string          `json:"instructions"`
	Schema       json.RawMessage `json:"schema"`
	Image        any             `json:"image"`
	Images       []any           `json:"images"`
	MaxTokens    int             `json:"maxTokens"`
	Shape        string          `json:"shape"`
	Audio        string          `json:"audio"`
	Language     string          `json:"language"`
	Text         string          `json:"text"`
	Voice        string          `json:"voice"`
}

func aiArg(a []any, allowed ...string) (aiArgs, error) {
	var out aiArgs
	if len(a) != 1 {
		return out, errArgs
	}
	m, ok := a[0].(map[string]any)
	if !ok {
		return out, errArgs
	}
	for k := range m {
		if !slices.Contains(allowed, k) {
			return out, fmt.Errorf("%w: ai does not take %q here; it takes %s", scripthost.ErrScript, textcap.Line(k, 40), strings.Join(allowed, ", "))
		}
	}
	return out, into(a, 0, &out)
}

func (a aiArgs) role(def ai.Role) ai.Role {
	if a.Role == "" {
		return def
	}
	return ai.Role(a.Role)
}

// picture reads an image of the script and encodes it again, so nothing but its pixels leaves the server.
func (r *aiRun) picture(ctx context.Context, v any) (ai.Picture, error) {
	var raw []byte
	var err error
	if ref, ok := v.(string); ok && strings.HasPrefix(ref, assets.Prefix) {
		id, ok := assets.ParseRef(ref)
		if !ok {
			return ai.Picture{}, errArgs
		}
		if r.store == nil {
			return ai.Picture{}, agenttools.ErrUnavailable
		}
		if _, raw, err = r.store.Read(ctx, id); err != nil {
			return ai.Picture{}, err
		}
	} else if raw, err = imageBytes([]any{v}, 0); err != nil {
		return ai.Picture{}, err
	}
	enc, _, _, err := assets.Normalize(raw)
	if err != nil {
		return ai.Picture{}, err
	}
	img, _, err := images.Decode(enc)
	if err != nil {
		return ai.Picture{}, err
	}
	if b := img.Bounds(); max(b.Dx(), b.Dy()) > maxAISide {
		if img, err = images.Thumb(img, maxAISide); err != nil {
			return ai.Picture{}, err
		}
	}
	out, err := images.Encode(img, "jpeg", 85)
	return ai.Picture{MIME: "image/jpeg", Data: out}, err
}

func (r *aiRun) pictures(ctx context.Context, a aiArgs) ([]ai.Picture, error) {
	list := a.Images
	if a.Image != nil {
		list = append([]any{a.Image}, list...)
	}
	if len(list) > ai.MaxImages {
		return nil, ai.ErrTooLarge
	}
	var out []ai.Picture
	for _, v := range list {
		p, err := r.picture(ctx, v)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (r *aiRun) text(ctx context.Context, a []any) (any, error) {
	in, err := aiArg(a, "role", "prompt", "system", "maxTokens")
	if err != nil {
		return nil, err
	}
	q := ai.TextCall{Role: in.role(ai.Fast), System: in.System, Prompt: in.Prompt, MaxTokens: in.MaxTokens}
	if q.Role == ai.Vision {
		return nil, ai.ErrInvalid
	}
	if err := q.Check(); err != nil {
		return nil, err
	}
	if err := r.begin(false); err != nil {
		return nil, err
	}
	out, n, err := r.svc.Text(ctx, r.caller, q)
	r.spent(n)
	return out, err
}

func (r *aiRun) extract(ctx context.Context, a []any) (any, error) {
	in, err := aiArg(a, "role", "input", "instructions", "schema", "image", "images", "maxTokens")
	if err != nil {
		return nil, err
	}
	if len(in.Schema) == 0 || string(in.Schema) == "null" {
		return nil, fmt.Errorf("%w: ai.extract needs a schema, for example s.object({ total: s.number() })", scripthost.ErrScript)
	}
	pics, err := r.pictures(ctx, in)
	if err != nil {
		return nil, err
	}
	def := ai.Fast
	if len(pics) > 0 {
		def = ai.Vision
	}
	prompt := in.Input
	if prompt == "" && len(pics) > 0 {
		prompt = "Read the pictures."
	}
	q := ai.ExtractCall{Role: in.role(def), System: in.Instructions, Prompt: prompt, Images: pics, MaxTokens: in.MaxTokens, Schema: in.Schema}
	if err := q.Check(); err != nil {
		return nil, err
	}
	if err := r.begin(false); err != nil {
		return nil, err
	}
	out, n, err := r.svc.Extract(ctx, r.caller, q)
	r.spent(n)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *aiRun) vision(ctx context.Context, a []any) (any, error) {
	in, err := aiArg(a, "role", "prompt", "system", "image", "images", "maxTokens")
	if err != nil {
		return nil, err
	}
	pics, err := r.pictures(ctx, in)
	if err != nil {
		return nil, err
	}
	if len(pics) == 0 {
		return nil, fmt.Errorf("%w: ai.vision needs image or images", scripthost.ErrScript)
	}
	q := ai.TextCall{Role: in.role(ai.Vision), System: in.System, Prompt: in.Prompt, Images: pics, MaxTokens: in.MaxTokens}
	if err := q.Check(); err != nil {
		return nil, err
	}
	if err := r.begin(false); err != nil {
		return nil, err
	}
	out, n, err := r.svc.Text(ctx, r.caller, q)
	r.spent(n)
	return out, err
}

func (r *aiRun) image(ctx context.Context, a []any) (any, error) {
	in, err := aiArg(a, "prompt", "shape")
	if err != nil {
		return nil, err
	}
	q := ai.ImageCall{Prompt: in.Prompt, Shape: in.Shape}
	if err := q.Check(); err != nil {
		return nil, err
	}
	if r.store == nil {
		return nil, agenttools.ErrUnavailable
	}
	if err := r.begin(true); err != nil {
		return nil, err
	}
	raw, n, err := r.svc.Image(ctx, r.caller, q)
	r.spent(n)
	if err != nil {
		return nil, err
	}
	saved, err := r.store.Save(ctx, r.owner, raw)
	if err != nil {
		return nil, err
	}
	return saved.Ref, nil
}

func decodeAudio(s string) ([]byte, error) {
	if base64.StdEncoding.DecodedLen(len(s)) > ai.MaxAudio+2 {
		return nil, ai.ErrTooLarge
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, errArgs
	}
	return b, nil
}

func (r *aiRun) transcribe(ctx context.Context, a []any) (any, error) {
	in, err := aiArg(a, "audio", "language")
	if err != nil {
		return nil, err
	}
	raw, err := decodeAudio(in.Audio)
	if err != nil {
		return nil, err
	}
	q := ai.AudioCall{Audio: raw, Language: in.Language}
	if err := q.Check(); err != nil {
		return nil, err
	}
	if err := r.begin(false); err != nil {
		return nil, err
	}
	out, n, err := r.svc.Transcribe(ctx, r.caller, q)
	r.spent(n)
	return out, err
}

func (r *aiRun) speak(ctx context.Context, a []any) (any, error) {
	in, err := aiArg(a, "text", "voice")
	if err != nil {
		return nil, err
	}
	q := ai.SpeechCall{Text: in.Text, Voice: in.Voice}
	if err := q.Check(); err != nil {
		return nil, err
	}
	if err := r.begin(false); err != nil {
		return nil, err
	}
	out, n, err := r.svc.Speak(ctx, r.caller, q)
	r.spent(n)
	if err != nil {
		return nil, err
	}
	return map[string]any{"format": out.Format, "data": base64.StdEncoding.EncodeToString(out.Data)}, nil
}

func (r *aiRun) embed(ctx context.Context, a []any) (any, error) {
	var texts []string
	if len(a) != 1 {
		return nil, errArgs
	}
	if one, ok := a[0].(string); ok {
		texts = []string{one}
	} else if err := into(a, 0, &texts); err != nil {
		return nil, err
	}
	if err := ai.CheckTexts(texts); err != nil {
		return nil, err
	}
	if err := r.begin(false); err != nil {
		return nil, err
	}
	out, n, err := r.svc.Embed(ctx, r.caller, texts)
	r.spent(n)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, ai.ErrAnswer
	}
	if len(b) > maxVectors {
		return nil, fmt.Errorf("%w: the vectors take more than 3 MiB; embed fewer texts in one call", scripthost.ErrTooLarge)
	}
	return json.RawMessage(b), nil
}

func (r *aiRun) module() scripthost.Module {
	fn := func(f func(ctx context.Context, a []any) (any, error)) scripthost.Func {
		return scripthost.Func{Need: "ai", Call: func(ctx context.Context, a []any) (any, error) {
			v, err := f(ctx, a)
			if err != nil {
				return nil, aiErr(err)
			}
			return v, nil
		}}
	}
	return scripthost.Module{
		"text": fn(r.text), "extract": fn(r.extract), "vision": fn(r.vision), "image": fn(r.image),
		"transcribe": fn(r.transcribe), "speak": fn(r.speak), "embed": fn(r.embed),
	}
}

func aiModule(svc ai.Service, store *assets.Service, slug, owner string) scripthost.Module {
	r := &aiRun{svc: svc, caller: ai.Caller{Skill: slug}, owner: owner}
	if store != nil {
		r.store = store
	}
	return r.module()
}

// aiTape is what a tape keeps of a call's argument: what went to the model only as hashes.
func aiTape(v any, stubbed func(string) string) any {
	hash := func(v any) any {
		b, _ := json.Marshal(v)
		return hashText(stubbed(string(b)))
	}
	m, ok := v.(map[string]any)
	if !ok {
		return hash(v)
	}
	out := make(map[string]any, len(m))
	for k, e := range m {
		switch k {
		case "role", "schema", "maxTokens", "shape", "language", "voice":
			out[k] = e
		default:
			out[k] = hash(e)
		}
	}
	return out
}

// aiFixture is one recorded answer. Without when it answers every call of its function.
type aiFixture struct {
	When   string          `json:"when"`
	Answer json.RawMessage `json:"answer"`
}

// fakeAI answers tests from fixtures/ai.json and has no way to a provider.
type fakeAI struct {
	all map[string][]aiFixture
	bad bool
}

func newFakeAI(files scripthost.Files) fakeAI {
	raw, ok := files[aiFixtures]
	if !ok {
		return fakeAI{}
	}
	var f fakeAI
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	f.bad = d.Decode(&f.all) != nil || d.More()
	return f
}

const aiFixtureShape = `{ "extract": [{ "when": "part of the input", "answer": { "total": 2.5 } }] }`

func (f fakeAI) answer(fn, what, kind string, out any) error {
	if f.bad {
		return fmt.Errorf("%w: %s cannot be read; it looks like %s", scripthost.ErrScript, aiFixtures, aiFixtureShape)
	}
	for _, x := range f.all[fn] {
		if strings.Contains(what, x.When) {
			if len(x.Answer) == 0 || json.Unmarshal(x.Answer, out) != nil {
				return fmt.Errorf("%w: the answer for ai.%s in %s must be %s", scripthost.ErrScript, fn, aiFixtures, kind)
			}
			return nil
		}
	}
	q, _ := json.Marshal(textcap.Line(what, 80))
	return fmt.Errorf("%w: tests never call a model, and %s has no answer for ai.%s with %s. Record one: run the function with skills_dryrun, then add what the model answered as { %q: [{ \"when\": \"part of that text\", \"answer\": %s }] }", scripthost.ErrScript, aiFixtures, fn, q, fn, kind)
}

func (f fakeAI) Text(_ context.Context, _ ai.Caller, r ai.TextCall) (string, int64, error) {
	fn := "text"
	if len(r.Images) > 0 {
		fn = "vision"
	}
	var out string
	err := f.answer(fn, r.Prompt, "a string", &out)
	return out, 0, err
}

func (f fakeAI) Extract(_ context.Context, _ ai.Caller, r ai.ExtractCall) (json.RawMessage, int64, error) {
	var out json.RawMessage
	if err := f.answer("extract", r.Prompt, "a value of the schema", &out); err != nil {
		return nil, 0, err
	}
	if err := scripthost.Validate(r.Schema, out, scripthost.DefaultLimits().MaxValueBytes); err != nil {
		return nil, 0, fmt.Errorf("%w: the answer for ai.extract in %s does not fit the schema: %s", scripthost.ErrScript, aiFixtures, errtext.Of(err))
	}
	return out, 0, nil
}

func (f fakeAI) Image(_ context.Context, _ ai.Caller, r ai.ImageCall) ([]byte, int64, error) {
	var ref string
	err := f.answer("image", r.Prompt, `an "asset:<sha256>"`, &ref)
	if _, ok := assets.ParseRef(ref); err == nil && !ok {
		err = fmt.Errorf("%w: the answer for ai.image in %s must be an \"asset:<sha256>\"", scripthost.ErrScript, aiFixtures)
	}
	return []byte(ref), 0, err
}

func (f fakeAI) Transcribe(_ context.Context, _ ai.Caller, r ai.AudioCall) (string, int64, error) {
	sum := sha256.Sum256(r.Audio)
	var out string
	err := f.answer("transcribe", "sha256 "+hex.EncodeToString(sum[:]), "a string", &out)
	return out, 0, err
}

func (f fakeAI) Speak(_ context.Context, _ ai.Caller, r ai.SpeechCall) (ai.Audio, int64, error) {
	var out struct {
		Format string `json:"format"`
		Data   []byte `json:"data"`
	}
	err := f.answer("speak", r.Text, `{ "format": "mp3", "data": "<base64>" }`, &out)
	return ai.Audio{Format: out.Format, Data: out.Data}, 0, err
}

func (f fakeAI) Embed(_ context.Context, _ ai.Caller, texts []string) ([][]float64, int64, error) {
	out := make([][]float64, len(texts))
	for i, t := range texts {
		if err := f.answer("embed", t, "a list of numbers for one text", &out[i]); err != nil {
			return nil, 0, err
		}
	}
	return out, 0, nil
}

// fakeStore hands the reference of an image fixture through.
type fakeStore struct{}

func (fakeStore) Read(context.Context, string) (assets.Asset, []byte, error) {
	return assets.Asset{}, bytes.Clone(onePixel), nil
}

func (fakeStore) Save(_ context.Context, _ string, ref []byte) (assets.Asset, error) {
	return assets.Asset{Ref: string(ref)}, nil
}

var onePixel, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")

func testAIModule(files scripthost.Files) scripthost.Module {
	return (&aiRun{svc: newFakeAI(files), store: fakeStore{}}).module()
}
