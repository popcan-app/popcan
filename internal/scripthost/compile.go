package scripthost

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"strings"
	"sync"

	"github.com/evanw/esbuild/pkg/api"
)

type Compiler struct {
	mu    sync.Mutex
	cap   int
	order *list.List
	items map[string]*list.Element
}

type compiled struct {
	key string
	js  string
	err error
}

func NewCompiler(capacity int) *Compiler {
	if capacity <= 0 {
		capacity = 256
	}
	return &Compiler{cap: capacity, order: list.New(), items: map[string]*list.Element{}}
}

func (c *Compiler) Compile(name, src string) (string, error) {
	sum := sha256.Sum256([]byte(name + "\x00" + src))
	key := hex.EncodeToString(sum[:])
	c.mu.Lock()
	if e, ok := c.items[key]; ok {
		c.order.MoveToFront(e)
		it := e.Value.(compiled)
		c.mu.Unlock()
		return it.js, it.err
	}
	c.mu.Unlock()
	js, err := transform(name, src)
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[key]; !ok {
		c.items[key] = c.order.PushFront(compiled{key: key, js: js, err: err})
		for c.order.Len() > c.cap {
			last := c.order.Back()
			c.order.Remove(last)
			delete(c.items, last.Value.(compiled).key)
		}
	}
	return js, err
}

func loaderFor(name string) api.Loader {
	switch path.Ext(name) {
	case ".js", ".mjs", ".cjs":
		return api.LoaderJS
	case ".json":
		return api.LoaderJSON
	}
	return api.LoaderTS
}

func transform(name, src string) (string, error) {
	res := api.Transform(src, api.TransformOptions{
		Loader:     loaderFor(name),
		Format:     api.FormatCommonJS,
		Target:     api.ES2017,
		Sourcefile: name,
		LogLevel:   api.LogLevelSilent,
		Platform:   api.PlatformNeutral,
	})
	if len(res.Errors) > 0 {
		msgs := make([]string, 0, min(len(res.Errors), 5))
		for _, e := range res.Errors[:min(len(res.Errors), 5)] {
			loc := ""
			if e.Location != nil {
				loc = fmt.Sprintf("%s:%d:%d: ", e.Location.File, e.Location.Line, e.Location.Column)
			}
			msgs = append(msgs, loc+e.Text)
		}
		return "", &CompileError{File: name, Messages: msgs}
	}
	return string(res.Code), nil
}

type CompileError struct {
	File     string
	Messages []string
}

func (e *CompileError) Error() string {
	return "scripthost: compile " + e.File + ": " + strings.Join(e.Messages, "; ")
}

func (e *CompileError) Unwrap() error { return ErrCompile }
