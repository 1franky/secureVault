package syncer

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/replica"
	"github.com/1franky/secureVault/internal/vault"
)

const (
	formatVersion = 1
	kindState     = "securevault-sync-state"
	kindMemory    = "securevault-sync-memory"
	// maxDocument evita que un archivo ajeno agote la memoria.
	maxDocument = 512 << 20
	// maxCounter evita que un contador ajeno se desborde.
	maxCounter = 1 << 53
)

// document es lo que un equipo publica en devices/<equipo>/state.sv, cifrado para la
// clave del Vault.
type document struct {
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	VaultID string `json:"vault_id"`
	Device  string `json:"device"`
	Name    string `json:"name"`
	// Number crece con cada publicación.
	Number  uint64    `json:"number"`
	Updated time.Time `json:"updated"`
	// Retired indica que el equipo dejó de sincronizar.
	Retired  bool     `json:"retired,omitempty"`
	Password password `json:"password"`
	// Forgotten indica, por equipo, la última publicación que ya no retiene archivos.
	Forgotten map[string]uint64 `json:"forgotten,omitempty"`
	Paths     []pathRecord      `json:"paths"`
}

// password describe keys/password.age. Seen contiene las sumas de los anteriores y
// permite saber cuál de dos contraseñas es la nueva.
type password struct {
	Current string   `json:"current,omitempty"`
	Seen    []string `json:"seen,omitempty"`
}

type pathRecord struct {
	Path    string            `json:"path"`
	Seen    map[string]uint64 `json:"seen"`
	Live    []versionRecord   `json:"live,omitempty"`
	Removed []versionRecord   `json:"removed,omitempty"`
}

type versionRecord struct {
	Device string      `json:"device"`
	N      uint64      `json:"n"`
	Author string      `json:"author"`
	Entry  vault.Entry `json:"entry"`
	// At es la fecha en que se retiró; solo figura en removed.
	At *time.Time `json:"at,omitempty"`
}

// encodeState ordena el estado para que dos iguales produzcan el mismo texto.
func encodeState(s replica.State) []pathRecord {
	list := make([]pathRecord, 0, len(s))
	byDot := func(a, b versionRecord) int {
		return cmp.Or(cmp.Compare(a.Device, b.Device), cmp.Compare(a.N, b.N))
	}
	for _, p := range slices.Sorted(maps.Keys(s)) {
		r := pathRecord{Path: p, Seen: s[p].Seen}
		for d, v := range s[p].Live {
			r.Live = append(r.Live, versionRecord{d.Device, d.N, v.Author, v.Entry, nil})
		}
		for d, v := range s[p].Removed {
			r.Removed = append(r.Removed, versionRecord{d.Device, d.N, v.Author, v.Entry, &v.At})
		}
		slices.SortFunc(r.Live, byDot)
		slices.SortFunc(r.Removed, byDot)
		list = append(list, r)
	}
	return list
}

// decodeState comprueba todo lo que el motor da por cierto.
func decodeState(list []pathRecord) (replica.State, error) {
	s := make(replica.State, len(list))
	for _, r := range list {
		bad := fmt.Errorf("registro no válido de %q: %w", r.Path, domain.ErrCorrupted)
		if _, ok := s[r.Path]; ok {
			return nil, bad
		}
		out := replica.Record{Live: map[replica.Dot]replica.Version{}, Seen: map[string]uint64{}, Removed: map[replica.Dot]replica.Removed{}}
		for device, n := range r.Seen {
			if !vault.IsID(device) || n == 0 || n > maxCounter {
				return nil, bad
			}
			out.Seen[device] = n
		}
		valid := func(v versionRecord) bool {
			return v.Entry.Path == r.Path && v.Entry.Valid() && v.N > 0 && v.N <= out.Seen[v.Device]
		}
		for _, v := range r.Live {
			d := replica.Dot{Device: v.Device, N: v.N}
			if _, repeated := out.Live[d]; repeated || !valid(v) || v.At != nil {
				return nil, bad
			}
			out.Live[d] = replica.Version{Entry: v.Entry, Author: v.Author}
		}
		for _, v := range r.Removed {
			d := replica.Dot{Device: v.Device, N: v.N}
			_, live := out.Live[d]
			if _, repeated := out.Removed[d]; repeated || live || !valid(v) || v.Entry.IsDir() || v.At == nil {
				return nil, bad
			}
			out.Removed[d] = replica.Removed{Version: replica.Version{Entry: v.Entry, Author: v.Author}, At: *v.At}
		}
		s[r.Path] = out
	}
	return s, nil
}

// seal convierte value en JSON y lo cifra para la clave del Vault.
func seal(value any, key *crypto.Identity) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if len(data) > maxDocument {
		return nil, errors.New("el Vault contiene demasiados elementos para sincronizarlo")
	}
	var out bytes.Buffer
	err = crypto.EncryptToRecipient(&out, bytes.NewReader(data), key.Recipient())
	return out.Bytes(), err
}

// unseal descifra lo que produjo seal, tras comprobar su tipo y versión.
func unseal(data []byte, key *crypto.Identity, kind string, value any) error {
	buf := &limitedBuffer{}
	if err := crypto.DecryptWithIdentity(buf, bytes.NewReader(data), key); err != nil {
		if errors.Is(err, domain.ErrInvalidCredential) {
			err = fmt.Errorf("es de otro Vault: %w", domain.ErrCorrupted)
		}
		return err
	}
	var header struct {
		Kind    string `json:"kind"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(buf.Bytes(), &header); err != nil || header.Kind != kind {
		return domain.ErrCorrupted
	}
	if header.Version != formatVersion {
		return fmt.Errorf("versión %d: %w", header.Version, domain.ErrUnsupportedVersion)
	}
	dec := json.NewDecoder(bytes.NewReader(buf.Bytes()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(value); err != nil {
		return fmt.Errorf("%w: %w", domain.ErrCorrupted, err)
	}
	return nil
}

type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxDocument {
		return 0, errors.New("el estado de sincronización es demasiado grande")
	}
	return b.Buffer.Write(p)
}

var _ io.Writer = (*limitedBuffer)(nil)

// memory es lo que este equipo recuerda entre sincronizaciones. Se guarda cifrada en
// la carpeta de configuración.
type memory struct {
	Kind    string       `json:"kind"`
	Version int          `json:"version"`
	VaultID string       `json:"vault_id"`
	Device  string       `json:"device"`
	Name    string       `json:"name"`
	Paths   []pathRecord `json:"paths"`
	// Manifest es la suma del manifiesto local que corresponde a Paths, y History, las
	// de los anteriores: si reaparece una, el Vault se repuso desde una copia.
	Manifest string   `json:"manifest"`
	History  []string `json:"history,omitempty"`
	// Pending existe mientras se reemplaza el manifiesto local.
	Pending *pending `json:"pending,omitempty"`

	Number uint64 `json:"number"`
	// Published es la suma del último state.sv propio, y Publishing, la del que se
	// estaba escribiendo. Cualquier otra es de un equipo con la misma identidad.
	Published  string `json:"published,omitempty"`
	Publishing string `json:"publishing,omitempty"`
	// Replaced indica que se tomó una identidad nueva y aún falta reunir el Vault.
	Replaced bool `json:"replaced,omitempty"`
	// Payload es la suma del contenido publicado, para no repetirlo.
	Payload   string            `json:"payload,omitempty"`
	Password  password          `json:"password"`
	Forgotten map[string]uint64 `json:"forgotten,omitempty"`
	// Devices es la publicación más reciente que se vio de cada equipo.
	Devices map[string]uint64 `json:"devices,omitempty"`
}

type pending struct {
	Paths    []pathRecord `json:"paths"`
	Manifest string       `json:"manifest"`
	// Before son los objetos que había en el Vault.
	Before []string `json:"before"`
}
