// Package replica fusiona los cambios que varios equipos hacen por separado en
// sus copias de un mismo Vault. Solo calcula: no lee ni escribe archivos. La
// regla se explica en docs/sincronizacion.md.
package replica

import (
	"maps"
	"time"

	"github.com/1franky/secureVault/internal/vault"
)

// Dot identifica de forma única una versión: el equipo que la creó y su número
// dentro de la ruta.
type Dot struct {
	Device string
	N      uint64
}

// Version es el contenido que un equipo dio a una ruta.
type Version struct {
	Entry vault.Entry
	// Author es el nombre del equipo, para mostrarlo en los conflictos.
	Author string
}

// Removed es una versión sustituida o eliminada que aún se puede recuperar.
type Removed struct {
	Version
	At time.Time
}

// Record es lo que se sabe de una ruta. No se modifica: se sustituye por otro.
type Record struct {
	// Live contiene las versiones vigentes. Si hay varias, se crearon a la vez.
	Live map[Dot]Version
	// Seen guarda, por equipo, el número más alto que se ha visto. Una versión
	// vista que no está en Live se sustituyó o eliminó.
	Seen map[string]uint64
	// Removed solo sirve para recuperar datos; no influye en la fusión.
	Removed map[Dot]Removed
}

// State es lo que un equipo sabe de cada ruta del Vault.
type State map[string]Record

func (r Record) saw(d Dot) bool { return r.Seen[d.Device] >= d.N }

func (r Record) clone() Record {
	c := Record{maps.Clone(r.Live), maps.Clone(r.Seen), maps.Clone(r.Removed)}
	if c.Live == nil {
		c.Live = map[Dot]Version{}
	}
	if c.Seen == nil {
		c.Seen = map[string]uint64{}
	}
	if c.Removed == nil {
		c.Removed = map[Dot]Removed{}
	}
	return c
}

// Merge reúne lo que saben a y b sin modificarlos. El resultado no depende del
// orden ni de cuántas veces se repita.
func Merge(a, b State) State {
	out := maps.Clone(a)
	if out == nil {
		out = State{}
	}
	for path, theirs := range b {
		if ours, ok := out[path]; ok {
			out[path] = mergeRecord(ours, theirs)
		} else {
			out[path] = theirs
		}
	}
	return out
}

func mergeRecord(a, b Record) Record {
	out := a.clone()
	for d := range a.Live {
		if _, ok := b.Live[d]; !ok && b.saw(d) {
			delete(out.Live, d)
		}
	}
	for d, v := range b.Live {
		if _, ok := a.Live[d]; !ok && !a.saw(d) {
			out.Live[d] = v
		}
	}
	for device, n := range b.Seen {
		out.Seen[device] = max(out.Seen[device], n)
	}
	for d, r := range b.Removed {
		if old, ok := out.Removed[d]; !ok || r.At.After(old.At) {
			out.Removed[d] = r
		}
	}
	return out
}

// Prune olvida las versiones retiradas antes de limit, que dejan de poder
// recuperarse. Que se eliminaron se sigue recordando.
func (s State) Prune(limit time.Time) State {
	out := maps.Clone(s)
	for path, r := range s {
		old := func(_ Dot, v Removed) bool { return v.At.Before(limit) }
		for d, v := range r.Removed {
			if old(d, v) {
				c := r.clone()
				maps.DeleteFunc(c.Removed, old)
				out[path] = c
				break
			}
		}
	}
	return out
}
