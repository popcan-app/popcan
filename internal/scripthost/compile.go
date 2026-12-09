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
	key      string
	js       string
	err      error
	warnings []Problem
}

func NewCompiler(capacity int) *Compiler {
	if capacity <= 0 {
		capacity = 256
	}
	return &Compiler{cap: capacity, order: list.New(), items: map[string]*list.Element{}}
}

func (c *Compiler) Compile(name, src string) (string, error) {
	js, _, err := c.compile(name, src)
	return js, err
}

func (c *Compiler) compile(name, src string) (string, []Problem, error) {
	sum := sha256.Sum256([]byte(name + "\x00" + src))
	key := hex.EncodeToString(sum[:])
	c.mu.Lock()
	if e, ok := c.items[key]; ok {
		c.order.MoveToFront(e)
		it := e.Value.(compiled)
		c.mu.Unlock()
		return it.js, it.warnings, it.err
	}
	c.mu.Unlock()
	js, warnings, err := transform(name, src)
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[key]; !ok {
		c.items[key] = c.order.PushFront(compiled{key: key, js: js, err: err, warnings: warnings})
		for c.order.Len() > c.cap {
			last := c.order.Back()
			c.order.Remove(last)
			delete(c.items, last.Value.(compiled).key)
		}
	}
	return js, warnings, err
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

func sourcemapFor(name string) api.SourceMap {
	if loaderFor(name) == api.LoaderJSON {
		return api.SourceMapNone
	}
	return api.SourceMapInline
}

func transform(name, src string) (string, []Problem, error) {
	res := api.Transform(src, api.TransformOptions{
		Loader:         loaderFor(name),
		Format:         api.FormatCommonJS,
		Target:         api.ES2017,
		Sourcefile:     name,
		LogLevel:       api.LogLevelSilent,
		Platform:       api.PlatformNeutral,
		Sourcemap:      sourcemapFor(name),
		SourcesContent: api.SourcesContentExclude,
	})
	warnings := toProblems(name, SeverityWarning, res.Warnings)
	if len(res.Errors) > 0 {
		problems := toProblems(name, SeverityError, res.Errors)
		msgs := make([]string, 0, min(len(problems), 5))
		for _, p := range problems[:min(len(problems), 5)] {
			msgs = append(msgs, fmt.Sprintf("%s:%d:%d: %s", p.File, p.Line, p.Column, p.Message))
		}
		return "", warnings, &CompileError{File: name, Messages: msgs, Problems: problems}
	}
	return string(res.Code), warnings, nil
}

type CompileError struct {
	File     string
	Messages []string
	Problems []Problem
}

func (e *CompileError) Error() string {
	return "scripthost: compile " + e.File + ": " + strings.Join(e.Messages, "; ")
}

func (e *CompileError) Unwrap() error { return ErrCompile }
