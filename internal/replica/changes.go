package replica

import (
	"time"

	"github.com/1franky/secureVault/internal/vault"
)

// massiveFiles es cuántos archivos se pueden eliminar sin pedir confirmación.
const massiveFiles = 20

// Device es un equipo que sincroniza. ID no se puede compartir ni reutilizar: un
// equipo restaurado de un respaldo necesita uno nuevo, o se perderían cambios.
type Device struct{ ID, Name string }

// Sync incorpora a base los cambios de este equipo y lo que saben los demás.
//
// base es el estado de la última sincronización y local, el contenido actual del
// Vault, que entonces era base.View(). Con base vacía todo lo de local es nuevo.
func Sync(base State, others []State, local []vault.Entry, device Device, now time.Time) State {
	out := Merge(base, nil)
	for _, o := range others {
		out = Merge(out, o)
	}

	current := make(map[string]vault.Entry, len(local))
	for _, e := range local {
		current[e.Path] = e
	}
	kept := map[string]bool{}
	for _, item := range base.View() {
		e, ok := current[item.Entry.Path]
		if ok && unchanged(item.Entry, e) {
			kept[e.Path] = true
			continue
		}
		// Solo se retira lo que este equipo veía; lo que acaba de llegar, no.
		for _, r := range item.refs {
			out.remove(r, now)
		}
	}

	objects := map[string]bool{}
	for _, r := range out {
		for _, v := range r.Live {
			objects[v.Entry.Object] = true
		}
	}
	for _, e := range local {
		// Un objeto que ya está vigente es el mismo archivo, no uno nuevo.
		if !kept[e.Path] && (e.IsDir() || !objects[e.Object]) {
			out.add(e, device)
		}
	}
	return out
}

// unchanged indica si el usuario no cambió el elemento. Volver a añadir el mismo
// contenido cambia el objeto y la fecha, pero no cuenta.
func unchanged(before, now vault.Entry) bool {
	return before.Type == now.Type && before.SHA256 == now.SHA256 && before.Executable == now.Executable
}

func (s State) remove(target ref, now time.Time) {
	v, ok := s[target.path].Live[target.dot]
	if !ok {
		return // Otro equipo ya la retiró.
	}
	r := s[target.path].clone()
	delete(r.Live, target.dot)
	if !v.Entry.IsDir() {
		r.Removed[target.dot] = Removed{v, now.UTC()}
	}
	s[target.path] = r
}

func (s State) add(e vault.Entry, device Device) {
	r := s[e.Path].clone()
	r.Seen[device.ID]++
	r.Live[Dot{device.ID, r.Seen[device.ID]}] = Version{e, device.Name}
	s[e.Path] = r
}

// Entries devuelve el contenido que debe tener el Vault.
func (s State) Entries() []vault.Entry {
	items := s.View()
	list := make([]vault.Entry, len(items))
	for i, item := range items {
		list[i] = item.Entry
	}
	return list
}

// Deletions cuenta los archivos de before que no están en after e indica si son
// tantos que hay que confirmarlo: más de 20 o más de la mitad.
func Deletions(before, after []vault.Entry) (count int, massive bool) {
	// Un archivo que cambió de nombre conserva su objeto, y uno que se sustituyó
	// conserva su ruta.
	paths, objects := map[string]bool{}, map[string]bool{}
	for _, e := range after {
		if !e.IsDir() {
			paths[foldKey(e.Path)] = true
			objects[e.Object] = true
		}
	}
	total := 0
	for _, e := range before {
		if e.IsDir() {
			continue
		}
		total++
		if !paths[foldKey(e.Path)] && !objects[e.Object] {
			count++
		}
	}
	return count, count > massiveFiles || count*2 > total
}
