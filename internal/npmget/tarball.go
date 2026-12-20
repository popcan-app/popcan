package npmget

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

const (
	// MaxTree is the most a module's packages may hold unpacked, all files counted.
	MaxTree = 20 << 20
	// MaxTarball is the largest tarball that is downloaded.
	MaxTarball = 20 << 20
	// MaxWasm is the largest WebAssembly file a package may hold.
	MaxWasm      = 2 << 20
	maxFiles     = 10_000
	maxEntries   = 20_000
	maxFilePath  = 300
	bundlePrefix = "node_modules/"
)

var ErrTarball = fmt.Errorf("%w: the package's tarball", ErrRefused)

// Unpacked is the files of one package by their path inside it, and how much all of them hold.
type Unpacked struct {
	Files map[string][]byte
	Size  int64
}

// Unpack reads an npm tarball (gzip, tar, one top folder) with at most budget bytes of files. Links, devices,
// paths that leave the package, a path twice, native addons and large WebAssembly are refused.
func Unpack(tgz []byte, budget int64) (Unpacked, error) {
	zr, err := gzip.NewReader(bytes.NewReader(tgz))
	if err != nil {
		return Unpacked{}, fmt.Errorf("%w is not gzip", ErrTarball)
	}
	tr := tar.NewReader(zr)
	out := Unpacked{Files: map[string][]byte{}}
	for entries := 0; ; entries++ {
		if entries >= maxEntries {
			return Unpacked{}, fmt.Errorf("%w has too many entries", ErrTarball)
		}
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Unpacked{}, fmt.Errorf("%w is not a tar archive", ErrTarball)
		}
		switch h.Typeflag {
		case tar.TypeDir, tar.TypeXGlobalHeader:
			continue
		case tar.TypeReg:
		case tar.TypeSymlink, tar.TypeLink:
			return Unpacked{}, fmt.Errorf("%w holds a link (%s)", ErrTarball, clipText(h.Name))
		default:
			return Unpacked{}, fmt.Errorf("%w holds something that is not a file (%s)", ErrTarball, clipText(h.Name))
		}
		name, err := inner(h.Name)
		if err != nil {
			return Unpacked{}, err
		}
		if _, dup := out.Files[name]; dup {
			return Unpacked{}, fmt.Errorf("%w holds %s twice", ErrTarball, clipText(name))
		}
		if len(out.Files) >= maxFiles {
			return Unpacked{}, fmt.Errorf("%w holds more than %d files", ErrTarball, maxFiles)
		}
		if err := vetFile(name, h.Size); err != nil {
			return Unpacked{}, err
		}
		if h.Size < 0 || out.Size+h.Size > budget {
			return Unpacked{}, fmt.Errorf("%w: the packages hold more than %d MiB", ErrTooLarge, MaxTree>>20)
		}
		b, err := io.ReadAll(io.LimitReader(tr, h.Size+1))
		if err != nil || int64(len(b)) != h.Size {
			return Unpacked{}, fmt.Errorf("%w is cut short", ErrTarball)
		}
		out.Size += h.Size
		out.Files[name] = b
	}
	if _, ok := out.Files["package.json"]; !ok {
		return Unpacked{}, fmt.Errorf("%w has no package.json", ErrTarball)
	}
	return out, nil
}

// inner is a tarball path without its top folder, refused when it could leave the package.
func inner(p string) (string, error) {
	top, rest, ok := strings.Cut(p, "/")
	clean := path.Clean(rest)
	switch {
	case !ok || top == "" || top == "." || top == ".." || rest == "" || len(p) > maxFilePath || strings.ContainsAny(p, "\\\x00:") || strings.HasPrefix(rest, "/"):
		return "", fmt.Errorf("%w holds a path that is not inside the package (%s)", ErrTarball, clipText(p))
	case clean != rest || clean == ".." || strings.HasPrefix(clean, "../"):
		return "", fmt.Errorf("%w holds a path that is not inside the package (%s)", ErrTarball, clipText(p))
	}
	for seg := range strings.SplitSeq(clean, "/") {
		if strings.EqualFold(seg, "node_modules") {
			return "", fmt.Errorf("%w bundles packages of its own (%s)", ErrNative, clipText(p))
		}
	}
	return clean, nil
}

func vetFile(name string, size int64) error {
	base := strings.ToLower(path.Base(name))
	switch {
	case strings.HasSuffix(base, ".node"):
		return fmt.Errorf("%w: %s is a native addon", ErrNative, clipText(name))
	case base == "binding.gyp":
		return fmt.Errorf("%w: %s builds native code", ErrNative, clipText(name))
	case strings.HasSuffix(base, ".wasm") && size > MaxWasm:
		return fmt.Errorf("%w: %s is WebAssembly over %d MiB", ErrTooLarge, clipText(name), MaxWasm>>20)
	}
	return nil
}

// forBundle are the files the bundler needs, under node_modules/<name>/: code, JSON and WebAssembly,
// without dot files, type declarations and source maps.
func forBundle(name string, u Unpacked, into map[string][]byte) {
	for p, b := range u.Files {
		if strings.HasPrefix(p, ".") || strings.Contains(p, "/.") || strings.HasSuffix(p, ".d.ts") || strings.HasSuffix(p, ".map") {
			continue
		}
		switch path.Ext(p) {
		case ".js", ".mjs", ".cjs", ".json", ".wasm", ".ts", ".mts", ".cts", ".tsx", ".jsx":
			into[bundlePrefix+name+"/"+p] = b
		}
	}
}
