// Package assets holds the files that are baked into the binary: the crawler
// image's Dockerfile, the queue runner script and the templates it uses.
package assets

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"path"
	"sort"
	"strings"
)

//go:embed files
var files embed.FS

// BuildContext returns a tar archive to pipe into `docker build -`.
func BuildContext() ([]byte, error) {
	names, err := fileNames()
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, name := range names {
		data, err := read(name)
		if err != nil {
			return nil, err
		}
		mode := int64(0o644)
		if strings.HasSuffix(name, ".sh") {
			mode = 0o755
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data))}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Hash identifies this version of the embedded files plus any extra inputs
// (such as the base image), so the crawler image is only rebuilt when one of
// them changes.
func Hash(extra ...string) (string, error) {
	names, err := fileNames()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, name := range names {
		data, err := read(name)
		if err != nil {
			return "", err
		}
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	for _, e := range extra {
		h.Write([]byte(e))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

func fileNames() ([]string, error) {
	entries, err := fs.ReadDir(files, "files")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// read returns an embedded file with Unix line endings, so a checkout with
// CRLF line endings on Windows still produces a working Linux image.
func read(name string) ([]byte, error) {
	data, err := files.ReadFile(path.Join("files", name))
	if err != nil {
		return nil, err
	}
	return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), nil
}
