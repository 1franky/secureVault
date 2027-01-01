package replica

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/1franky/secureVault/internal/vault"
)

const (
	typeDir = "dir"
	// maxName es el límite de bytes de un nombre en los sistemas habituales.
	maxName   = 255
	maxAuthor = 40
	maxExt    = 32
)

// Item es un elemento tal como debe verse en el Vault.
type Item struct {
	Entry vault.Entry
	// Conflict indica que otra versión conserva el nombre original.
	Conflict bool

	// refs son las versiones que representa: varias si su contenido es igual, y
	// ninguna en una carpeta que solo existe por lo que contiene.
	refs []ref
}

type ref struct {
	path string
	dot  Dot
}

func (r ref) compare(o ref) int {
	return cmp.Or(cmp.Compare(r.path, o.path), cmp.Compare(r.dot.Device, o.dot.Device), cmp.Compare(r.dot.N, o.dot.N))
}

// version es una versión vigente junto con su origen.
type version struct {
	ref
	Version
}

// newer ordena de la más reciente a la más antigua. Si coinciden va antes la
// primera ruta, que da el nombre a un objeto repetido.
func newer(a, b version) int {
	return cmp.Or(b.Entry.Modified.Compare(a.Entry.Modified), a.compare(b.ref))
}

// node es un nombre dentro de una carpeta. Reúne los que algunos sistemas no
// distinguen, como «Foto» y «foto».
type node struct {
	name     string // El menor, para que todos los equipos elijan el mismo.
	dirs     []version
	files    []version
	children map[string]*node
}

func (n *node) child(name string) *node {
	if n.children == nil {
		n.children = map[string]*node{}
	}
	k := foldKey(name)
	c := n.children[k]
	if c == nil {
		c = &node{name: name}
		n.children[k] = c
	}
	c.name = min(c.name, name)
	return c
}

// foldKey iguala los nombres que se confunden en macOS o Windows.
func foldKey(name string) string {
	return norm.NFD.String(cases.Fold().String(norm.NFD.String(name)))
}

// View calcula el contenido del Vault; cada carpeta precede a lo que contiene.
// Solo depende del estado, para que todos los equipos muestren lo mismo.
func (s State) View() []Item {
	root := &node{}
	// Un objeto puede figurar en dos rutas si alguien se unió con una copia del
	// Vault. Se muestra una sola vez, en la primera.
	home := map[string]*node{}
	for _, p := range slices.Sorted(maps.Keys(s)) {
		live := s[p].Live
		if len(live) == 0 {
			continue
		}
		var at *node
		for d, v := range live {
			ver := version{ref{p, d}, v}
			if !v.Entry.IsDir() {
				if n := home[v.Entry.Object]; n != nil {
					n.files = append(n.files, ver)
					continue
				}
			}
			if at == nil {
				at = root
				for name := range strings.SplitSeq(p, "/") {
					at = at.child(name)
				}
			}
			if v.Entry.IsDir() {
				at.dirs = append(at.dirs, ver)
			} else {
				home[v.Entry.Object] = at
				at.files = append(at.files, ver)
			}
		}
	}
	return root.render("", nil)
}

// render añade a out el contenido de n, que está en la carpeta dir.
func (n *node) render(dir string, out []Item) []Item {
	used := map[string]bool{}
	for k := range n.children {
		used[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(n.children)) {
		c := n.children[k]
		isDir := len(c.dirs)+len(c.children) > 0
		if isDir {
			out = c.renderDir(path.Join(dir, c.name), out)
		}
		for i, group := range sameContent(c.files) {
			first := group[0]
			item := Item{Entry: first.Entry, Conflict: i > 0 || isDir}
			for _, v := range group {
				item.refs = append(item.refs, v.ref)
				// Windows no conserva este permiso: basta con que lo tenga una.
				item.Entry.Executable = item.Entry.Executable || v.Entry.Executable
			}
			name := path.Base(first.path)
			if item.Conflict {
				name = conflictName(name, first.Version, used)
			}
			item.Entry.Path = path.Join(dir, name)
			out = append(out, item)
		}
	}
	return out
}

func (n *node) renderDir(p string, out []Item) []Item {
	at := len(out)
	out = n.render(p, append(out, Item{Entry: vault.Entry{Path: p, Type: typeDir}}))
	item := &out[at]
	var latest time.Time
	for _, v := range n.dirs {
		item.refs = append(item.refs, v.ref)
		if v.Entry.Modified.After(latest) {
			latest = v.Entry.Modified
		}
	}
	slices.SortFunc(item.refs, ref.compare)
	if len(n.dirs) == 0 {
		for _, inside := range out[at+1:] {
			if inside.Entry.Modified.After(latest) {
				latest = inside.Entry.Modified
			}
		}
	}
	item.Entry.Modified = latest
	return out
}

// sameContent agrupa las versiones con el mismo contenido. El primer grupo, y la
// primera versión de cada uno, son los más recientes.
func sameContent(list []version) [][]version {
	slices.SortFunc(list, newer)
	var groups [][]version
	index := map[string]int{}
	for _, v := range list {
		i, ok := index[v.Entry.SHA256]
		if !ok {
			i = len(groups)
			index[v.Entry.SHA256] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], v)
	}
	return groups
}

// conflictName crea un nombre como «informe (conflicto de Portátil
// 2026-12-31).pdf» que no esté en used, y lo añade.
func conflictName(name string, v Version, used map[string]bool) string {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" || len(ext) > maxExt {
		stem, ext = name, ""
	}
	for i := 1; ; i++ {
		mark := fmt.Sprintf(" (conflicto de %s %s)", cleanAuthor(v.Author), v.Entry.Modified.UTC().Format(time.DateOnly))
		if i > 1 {
			mark += fmt.Sprintf(" %d", i)
		}
		full := truncate(stem, maxName-len(mark)-len(ext)) + mark + ext
		if k := foldKey(full); !used[k] {
			used[k] = true
			return full
		}
	}
}

// cleanAuthor quita lo que no puede formar parte de un nombre de archivo.
func cleanAuthor(name string) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r == utf8.RuneError || !unicode.IsPrint(r) {
			return '-'
		}
		return r
	}, name)
	name = strings.TrimSpace(truncate(name, maxAuthor))
	if name == "" {
		return "otro equipo"
	}
	return name
}

// truncate acorta s a size bytes como mucho, sin partir un carácter.
func truncate(s string, size int) string {
	if len(s) <= size {
		return s
	}
	for size > 0 && !utf8.RuneStart(s[size]) {
		size--
	}
	return s[:size]
}
