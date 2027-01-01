package replica

import (
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1franky/secureVault/internal/vault"
)

var (
	trials = flag.Int("trials", 4000, "ensayos de la simulación")
	seed   = flag.Uint64("seed", 1, "primera semilla de la simulación")

	day = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

	mac     = Device{"a", "Mac"}
	windows = Device{"b", "Portátil"}
	linux   = Device{"c", "Torre"}
)

func file(p, content string, days int) vault.Entry {
	return vault.Entry{
		Path: p, Type: "file", SHA256: content, Object: "objeto de " + p + content,
		Modified: day.AddDate(0, 0, days),
	}
}

func folder(p string) vault.Entry { return vault.Entry{Path: p, Type: "dir", Modified: day} }

func start(entries ...vault.Entry) State { return Sync(nil, nil, entries, mac, day) }

// meet devuelve lo que ven dos equipos que partieron de base y cambiaron su Vault.
func meet(t *testing.T, base State, a, b []vault.Entry) State {
	t.Helper()
	sa, sb := Sync(base, nil, a, mac, day), Sync(base, nil, b, windows, day)
	merged := Merge(sa, sb)
	if other := Merge(sb, sa); !reflect.DeepEqual(merged, other) {
		t.Fatalf("la fusión depende del orden:\n%v\n%v", merged, other)
	}
	// Fusionar a la vez que se detectan los cambios locales da lo mismo.
	if other := Sync(base, []State{sb}, a, mac, day); !reflect.DeepEqual(other.Entries(), merged.Entries()) {
		t.Fatalf("Sync no coincide con Merge:\n%v\n%v", other.Entries(), merged.Entries())
	}
	checkView(t, merged)
	return merged
}

func show(s State) []string {
	list := []string{}
	for _, e := range s.Entries() {
		if e.IsDir() {
			list = append(list, e.Path+"/")
		} else {
			list = append(list, e.Path+"="+e.SHA256)
		}
	}
	return list
}

// checkView comprueba lo que exige el manifiesto del Vault.
func checkView(t *testing.T, s State) {
	t.Helper()
	dirs, keys, objects := map[string]bool{".": true}, map[string]bool{}, map[string]bool{}
	for _, e := range s.Entries() {
		k := foldKey(e.Path)
		if !fs.ValidPath(e.Path) || !dirs[path.Dir(e.Path)] || keys[k] || len(path.Base(e.Path)) > maxName {
			t.Fatalf("ruta no válida o repetida: %q en %q", e.Path, show(s))
		}
		keys[k] = true
		if e.IsDir() {
			dirs[e.Path] = true
		} else if objects[e.Object] {
			t.Fatalf("objeto repetido: %q", e.Path)
		}
		objects[e.Object] = true
	}
}

func TestRules(t *testing.T) {
	x, d := file("x.txt", "1", 0), folder("d")
	type entries = []vault.Entry
	tests := []struct {
		name       string
		base, a, b entries
		want       []string
	}{
		{"cambia uno", entries{x}, entries{file("x.txt", "2", 1)}, entries{x}, []string{"x.txt=2"}},
		{"cambia uno con fecha anterior", entries{x}, entries{file("x.txt", "2", -9)}, entries{x}, []string{"x.txt=2"}},
		{"elimina uno", entries{x}, nil, entries{x}, []string{}},
		{"eliminan los dos", entries{x}, nil, nil, []string{}},
		{
			"cambian los dos", entries{x}, entries{file("x.txt", "2", 1)}, entries{file("x.txt", "3", 2)},
			[]string{"x.txt=3", "x (conflicto de Mac 2027-01-01).txt=2"},
		},
		{"elimina y cambia", entries{x}, nil, entries{file("x.txt", "3", 1)}, []string{"x.txt=3"}},
		{
			"elimina la carpeta y añade dentro", entries{d, file("d/x", "1", 0)}, nil,
			entries{d, file("d/x", "1", 0), file("d/y", "2", 0)}, []string{"d/", "d/y=2"},
		},
		{"añaden el mismo contenido", nil, entries{file("x", "1", 0)}, entries{file("x", "1", 5)}, []string{"x=1"}},
		{"añaden la misma carpeta", nil, entries{d, file("d/x", "1", 0)}, entries{d, file("d/y", "2", 0)}, []string{"d/", "d/x=1", "d/y=2"}},
		{
			"mayúsculas y acentos", nil, entries{file("Canción", "1", 1)}, entries{file("cancio\u0301n", "2", 0)},
			[]string{"Canción=1", "cancio\u0301n (conflicto de Portátil 2026-12-31)=2"},
		},
		{
			"carpetas que solo difieren en mayúsculas", nil, entries{folder("D"), file("D/x", "1", 0)}, entries{d, file("d/y", "2", 0)},
			[]string{"D/", "D/x=1", "D/y=2"},
		},
		{
			"archivo y carpeta", nil, entries{file("d", "1", 0)}, entries{d, file("d/x", "2", 0)},
			[]string{"d/", "d/x=2", "d (conflicto de Mac 2026-12-31)=1"},
		},
		{
			"nombre de conflicto ocupado", entries{x},
			entries{file("x.txt", "2", 1), file("x (conflicto de Mac 2027-01-01).txt", "4", 0)}, entries{file("x.txt", "3", 2)},
			[]string{"x (conflicto de Mac 2027-01-01).txt=4", "x.txt=3", "x (conflicto de Mac 2027-01-01) 2.txt=2"},
		},
		{
			"archivo oculto", nil, entries{file(".perfil", "1", 0)}, entries{file(".perfil", "2", 1)},
			[]string{".perfil=2", ".perfil (conflicto de Mac 2026-12-31)=1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := show(meet(t, start(tt.base...), tt.a, tt.b)); !slices.Equal(got, tt.want) {
				t.Errorf("\n se ve %q\nquiero %q", got, tt.want)
			}
		})
	}
}

// Resolver un conflicto en un equipo lo resuelve en todos.
func TestResolveConflict(t *testing.T) {
	s := meet(t, start(file("x", "1", 0)), []vault.Entry{file("x", "2", 1)}, []vault.Entry{file("x", "3", 2)})
	view := s.View()
	if len(view) != 2 || view[0].Conflict || !view[1].Conflict {
		t.Fatalf("conflicto mal señalado: %+v", view)
	}
	for i, want := range []string{"x=2", "x=3"} { // Al eliminar la principal, la otra recupera el nombre.
		left := Sync(s, nil, slices.Delete(s.Entries(), i, i+1), linux, day)
		if got := show(Merge(s, left)); !slices.Equal(got, []string{want}) {
			t.Errorf("queda %q; quiero %q", got, want)
		}
	}
}

func TestReaddSameContent(t *testing.T) {
	s := start(file("x", "1", 0))
	again := file("x", "1", 7)
	again.Object = "otro"
	if got := Sync(s, nil, []vault.Entry{again}, windows, day); !reflect.DeepEqual(got, s) {
		t.Errorf("cuenta como cambio: %v", got)
	}
	again.Executable = true
	if got := Sync(s, nil, []vault.Entry{again}, windows, day).Entries(); len(got) != 1 || !got[0].Executable {
		t.Errorf("no conserva el permiso de ejecución: %v", got)
	}
}

// Unirse con una copia que ya contiene un conflicto no lo duplica.
func TestJoinWithCopy(t *testing.T) {
	s := meet(t, start(file("x", "1", 0)), []vault.Entry{file("x", "2", 1)}, []vault.Entry{file("x", "3", 2)})
	copied := s.Entries()
	if got := Sync(nil, []State{s}, copied, linux, day); !slices.Equal(show(got), show(s)) {
		t.Errorf("se ve %q; quiero %q", show(got), show(s))
	}
	// Lo que otro equipo elimina mientras tanto no reaparece por haberse unido.
	deleted := Sync(s, nil, copied[1:], windows, day)
	if got := show(Merge(Sync(nil, []State{s}, copied, linux, day), deleted)); !slices.Equal(got, []string{"x=2"}) {
		t.Errorf("reaparece: %q", got)
	}
	// Tampoco se duplica si el estado de los demás llega después.
	late := Merge(Sync(nil, nil, copied, linux, day), s)
	checkView(t, late)
	if !slices.Equal(show(late), show(s)) {
		t.Errorf("se ve %q; quiero %q", show(late), show(s))
	}
}

func TestRemovedAndPrune(t *testing.T) {
	s := Sync(start(file("x", "1", 0), folder("d")), nil, nil, windows, day)
	removed := s["x"].Removed
	if len(removed) != 1 || removed[Dot{"a", 1}].Entry.SHA256 != "1" || len(s["d"].Removed) != 0 {
		t.Fatalf("eliminados: %v", s)
	}
	pruned := s.Prune(func(v Removed) bool { return v.Entry.Path == "x" })
	if len(pruned["x"].Removed) != 0 || len(s["x"].Removed) != 1 {
		t.Error("Prune no olvida o modifica el original")
	}
	// Un equipo atrasado no hace que reaparezca.
	if got := Merge(start(file("x", "1", 0), folder("d")), pruned); len(got.View()) != 0 {
		t.Errorf("reaparece: %q", show(got))
	}
}

func TestRecover(t *testing.T) {
	base := start(file("x", "1", 0))
	s := Sync(base, nil, []vault.Entry{file("x", "2", 1)}, mac, day)
	old := s.Recoverable()
	if len(old) != 1 || old[0].Entry.SHA256 != "1" {
		t.Fatalf("recuperables: %v", old)
	}
	s = s.Recover(old[0], windows)
	if got := show(s); !slices.Equal(got, []string{"x=2", "x (conflicto de Portátil 2026-12-31)=1"}) {
		t.Errorf("se ve %q", got)
	}
	if left := s.Recoverable(); len(left) != 0 {
		t.Errorf("sigue como recuperable: %v", left)
	}
	checkView(t, s)
}

// Un equipo repuesto desde una copia no elimina lo que le falta.
func TestRejoin(t *testing.T) {
	x, y, z := file("x", "1", 0), file("y", "1", 0), file("z", "3", 0)
	s := Sync(start(x), nil, []vault.Entry{file("x", "2", 1), y}, mac, day)
	old := []vault.Entry{x, z} // z es nuevo: nadie lo conoce.
	if got := show(Rejoin([]State{s}, old, windows, true, day)); !slices.Equal(got, []string{"x=2", "y=1", "z=3"}) {
		t.Errorf("sin lo retirado se ve %q", got)
	}
	want := []string{"x=2", "x (conflicto de Portátil 2026-12-31)=1", "y=1", "z=3"}
	if got := show(Rejoin([]State{s}, old, windows, false, day)); !slices.Equal(got, want) {
		t.Errorf("se ve %q; quiero %q", got, want)
	}
}

func TestConflictNames(t *testing.T) {
	v := Version{file("x", "1", 0), "a/b:c\n" + strings.Repeat("ñ", 100)}
	for _, name := range []string{strings.Repeat("ñ", 127), strings.Repeat("a", 240) + ".pdf", "a." + strings.Repeat("b", 250)} {
		used := map[string]bool{}
		first, second := conflictName(name, v, used), conflictName(name, v, used)
		for _, got := range []string{first, second} {
			if len(got) > maxName || !fs.ValidPath(got) || strings.ContainsAny(got, "/:\n") {
				t.Errorf("nombre no válido: %q", got)
			}
		}
		if first == second {
			t.Errorf("nombre repetido: %q", first)
		}
	}
	if got := cleanAuthor(" "); got != "otro equipo" {
		t.Errorf("autor vacío: %q", got)
	}
}

func TestDeletions(t *testing.T) {
	list := func(n int) []vault.Entry {
		out := []vault.Entry{folder("d")}
		for i := range n {
			out = append(out, file(fmt.Sprintf("d/%d", i), fmt.Sprint(i), 0))
		}
		return out
	}
	tests := []struct {
		before, after int
		massive       bool
	}{{0, 0, false}, {1, 0, true}, {2, 1, false}, {3, 1, true}, {100, 80, false}, {100, 79, true}, {5, 9, false}}
	for _, tt := range tests {
		n, massive := Deletions(list(tt.before), list(tt.after))
		if n != max(tt.before-tt.after, 0) || massive != tt.massive {
			t.Errorf("de %d a %d: %d, %v", tt.before, tt.after, n, massive)
		}
	}
	moved, changed := file("x", "1", 0), file("X", "2", 0)
	moved.Path = "y"
	for _, after := range []vault.Entry{moved, changed} {
		if n, _ := Deletions([]vault.Entry{file("x", "1", 0)}, []vault.Entry{after}); n != 0 {
			t.Errorf("%q cuenta como eliminado", after.Path)
		}
	}
}

// machine es un equipo simulado. made y gone son los objetos que el usuario
// añadió y retiró desde la última sincronización.
type machine struct {
	id         Device
	state      State
	local      map[string]vault.Entry
	origin     map[string][]string // Objetos que representa cada ruta sin cambiar.
	made, gone map[string]bool
	published  []State
}

func (m *machine) reset(s State) {
	m.state, m.local, m.origin = s, map[string]vault.Entry{}, map[string][]string{}
	m.made, m.gone = map[string]bool{}, map[string]bool{}
	for _, item := range s.View() {
		m.local[item.Entry.Path] = item.Entry
		for _, r := range item.refs {
			if o := s[r.path].Live[r.dot].Entry.Object; o != "" {
				m.origin[item.Entry.Path] = append(m.origin[item.Entry.Path], o)
			}
		}
	}
}

func (m *machine) drop(p string) {
	for _, o := range m.origin[p] {
		m.gone[o] = true
	}
	delete(m.origin, p)
	delete(m.made, m.local[p].Object)
	delete(m.local, p)
}

// edit hace un cambio al azar en el Vault del equipo, como lo haría el usuario.
func (m *machine) edit(r *rand.Rand, next *int) {
	paths := slices.Sorted(maps.Keys(m.local))
	if len(paths) > 0 && r.IntN(3) == 0 {
		p := paths[r.IntN(len(paths))]
		for _, q := range paths {
			if q == p || strings.HasPrefix(q, p+"/") {
				m.drop(q)
			}
		}
		return
	}
	names := []string{"x", "X", "y.txt", "ñ", "n\u0303"}
	p := names[r.IntN(len(names))]
	if r.IntN(2) == 0 {
		p = []string{"d", "D", "x"}[r.IntN(3)] + "/" + p
	}
	if len(paths) > 0 && r.IntN(2) == 0 {
		p = paths[r.IntN(len(paths))]
	}
	*next++
	e := vault.Entry{
		Path: p, Type: "file", Object: fmt.Sprint(*next), SHA256: fmt.Sprint("c", *next),
		Modified: day.AddDate(0, 0, r.IntN(20)), Executable: r.IntN(4) == 0,
	}
	if r.IntN(5) == 0 {
		e.SHA256 = "común" // Varios equipos añaden el mismo archivo.
	}
	parent := path.Dir(p)
	if m.local[p].Type == "dir" || m.local[parent].Type == "file" {
		return
	}
	for _, item := range m.state.View() {
		if item.Entry.Path == p && unchanged(item.Entry, e) {
			return // No sería un cambio.
		}
	}
	if parent != "." && m.local[parent].Type == "" {
		m.local[parent] = folder(parent)
	}
	m.drop(p)
	m.local[p] = e
	m.made[e.Object] = true
}

func (m *machine) entries() []vault.Entry {
	return slices.SortedFunc(maps.Values(m.local), func(a, b vault.Entry) int { return strings.Compare(a.Path, b.Path) })
}

// TestSimulation comprueba con equipos, cambios y retrasos al azar que todos
// acaban viendo lo mismo, que nada se pierde y que lo eliminado no reaparece.
// Para repetir más ensayos: go test ./internal/replica -args -trials 200000.
func TestSimulation(t *testing.T) {
	const parts = 8
	for part := range parts {
		t.Run(fmt.Sprint(part), func(t *testing.T) {
			t.Parallel()
			conflicts := 0
			for i := part; i < *trials; i += parts {
				n := *seed + uint64(i)
				if simulate(t, n) {
					conflicts++
				}
				if t.Failed() {
					t.Fatalf("semilla %d", n)
				}
			}
			if conflicts < *trials/parts/10 {
				t.Errorf("solo %d ensayos con conflictos: la simulación no comprueba nada", conflicts)
			}
		})
	}
}

func simulate(t *testing.T, n uint64) (conflict bool) {
	r := rand.New(rand.NewPCG(n, 0))
	var all []State // Lo último que publicó cada identidad retirada.
	devices := make([]*machine, 2+r.IntN(3))
	ids := 0
	newID := func() Device { ids++; return Device{fmt.Sprint("equipo", ids), fmt.Sprint("Equipo ", ids%2)} }
	for i := range devices {
		devices[i] = &machine{id: newID(), published: []State{{}}}
		devices[i].reset(State{})
	}
	made, gone, next := map[string]bool{}, map[string]bool{}, 0

	sync := func(m *machine, others []State) {
		s := Sync(m.state, others, m.entries(), m.id, day)
		maps.Copy(made, m.made)
		maps.Copy(gone, m.gone)
		checkView(t, s)
		if again := Sync(s, others, s.Entries(), m.id, day); !reflect.DeepEqual(again, s) {
			t.Error("sincronizar sin cambios modifica el estado")
		}
		m.reset(s)
		m.published = append(m.published, s)
	}
	for range 5 + r.IntN(30) {
		m := devices[r.IntN(len(devices))]
		switch a := r.IntN(100); {
		case a < 55:
			m.edit(r, &next)
		case a < 95: // Lee estados atrasados de algunos equipos.
			var others []State
			for _, o := range devices {
				if r.IntN(2) == 0 {
					others = append(others, o.published[max(0, len(o.published)-1-r.IntN(3))])
				}
			}
			sync(m, others)
		default: // Restaura un respaldo y toma otra identidad.
			all = append(all, m.published[len(m.published)-1])
			m.id = newID()
			m.reset(m.published[r.IntN(len(m.published))])
			m.published = []State{m.state}
		}
	}

	for _, m := range devices {
		sync(m, nil)
	}
	for _, m := range devices {
		all = append(all, m.state)
	}
	var final State
	for i := range devices {
		s := State{}
		for _, j := range r.Perm(len(all)) {
			s = Merge(s, all[j])
		}
		if i == 0 {
			final = s
		} else if !reflect.DeepEqual(s, final) || !reflect.DeepEqual(s.View(), final.View()) {
			t.Error("los equipos no coinciden")
		}
	}
	checkView(t, final)

	live, visible := final.Objects(), map[string]bool{}
	for _, item := range final.View() {
		conflict = conflict || item.Conflict
		for _, ref := range item.refs {
			visible[final[ref.path].Live[ref.dot].Entry.Object] = true
		}
	}
	for o := range made {
		if !gone[o] && !live[o] {
			t.Errorf("se perdió el objeto %s", o)
		}
		if gone[o] && live[o] {
			t.Errorf("reapareció el objeto %s", o)
		}
	}
	for o := range live {
		if !visible[o] {
			t.Errorf("el objeto %s no se ve", o)
		}
	}
	return conflict
}

func BenchmarkSync(b *testing.B) {
	var list []vault.Entry
	for i := range 100 {
		list = append(list, folder(fmt.Sprint("carpeta", i)))
		for j := range 500 {
			list = append(list, file(fmt.Sprintf("carpeta%d/Canción %d.mp3", i, j), fmt.Sprint(i, j), 0))
		}
	}
	s := start(list...)
	for b.Loop() {
		Sync(s, []State{s, s}, list, windows, day).View()
	}
}
