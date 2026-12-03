package e2erun

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Entry is one file of a Tree: a regular file by its bytes, a symbolic link by
// its target (links are never followed).
type Entry struct {
	Link bool
	Data []byte
}

func (e Entry) same(o Entry) bool { return e.Link == o.Link && bytes.Equal(e.Data, o.Data) }

// Tree maps relative paths to entries and remembers insertion order, which is
// the order failures are reported in.
type Tree struct {
	keys    []string
	entries map[string]Entry
}

// NewTree returns an empty Tree.
func NewTree() *Tree { return &Tree{entries: map[string]Entry{}} }

// Set adds or replaces the entry at rel.
func (t *Tree) Set(rel string, e Entry) {
	if _, ok := t.entries[rel]; !ok {
		t.keys = append(t.keys, rel)
	}
	t.entries[rel] = e
}

// Get returns the entry at rel.
func (t *Tree) Get(rel string) (Entry, bool) {
	e, ok := t.entries[rel]
	return e, ok
}

// Len is the number of entries.
func (t *Tree) Len() int { return len(t.entries) }

// Paths lists the paths in insertion order.
func (t *Tree) Paths() []string { return t.keys }

// ReadTree reads dir into a Tree. Names in ignore are skipped at every depth, a
// missing dir gives an empty tree, and entries are visited in name order
// (UTF-16 code unit order, like the JavaScript runner this replaces).
func ReadTree(dir string, ignore map[string]bool) (*Tree, error) {
	t := NewTree()
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return t, nil // a missing tree is an empty tree
		}
		return nil, err
	}
	var walk func(d string) error
	walk = func(d string) error {
		des, err := os.ReadDir(d)
		if err != nil {
			return err
		}
		names := make([]string, len(des))
		byName := make(map[string]os.DirEntry, len(des))
		for i, e := range des {
			names[i] = e.Name()
			byName[e.Name()] = e
		}
		sortUTF16(names)
		for _, name := range names {
			if ignore[name] {
				continue
			}
			e := byName[name]
			p := filepath.Join(d, name)
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			switch typ := e.Type(); {
			case typ&os.ModeSymlink != 0:
				target, err := os.Readlink(p)
				if err != nil {
					return err
				}
				t.Set(rel, Entry{Link: true, Data: []byte(target)})
			case typ.IsDir():
				if err := walk(p); err != nil {
					return err
				}
			case typ.IsRegular():
				data, err := os.ReadFile(p) //nolint:gosec // G304: paths come from the scenario directories under the repository
				if err != nil {
					return fmt.Errorf("reading %s: %w", p, err)
				}
				t.Set(rel, Entry{Data: data})
			}
		}
		return nil
	}
	if err := walk(dir); err != nil {
		return nil, err
	}
	return t, nil
}

// RemovedPaths lists the paths present in orig but not in got, sorted. An
// expected tree records only added or changed files, so it cannot represent a
// deletion.
func RemovedPaths(orig, got *Tree) []string {
	var out []string
	for _, rel := range orig.keys {
		if _, ok := got.entries[rel]; !ok {
			out = append(out, rel)
		}
	}
	sortUTF16(out)
	return out
}

// SameTrees reports whether a and b hold the same paths with the same content.
func SameTrees(a, b *Tree) bool {
	if a.Len() != b.Len() {
		return false
	}
	for rel, e := range a.entries {
		o, ok := b.entries[rel]
		if !ok || !e.same(o) {
			return false
		}
	}
	return true
}
