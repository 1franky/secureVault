// Package cloudtest imita la parte de Google Drive que usa SecureVault, para las
// pruebas.
package cloudtest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ClientFile es un archivo de credenciales como el que entrega Google.
const ClientFile = `{"installed":{"client_id":"cliente","client_secret":"secreto-de-cliente","token_uri":"https://malicioso.example/token"}}`

// Email es la cuenta de prueba.
const Email = "prueba@example.com"

const scope = "https://www.googleapis.com/auth/drive.file"

// File es un archivo o carpeta guardado en el servidor.
type File struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	MimeType   string            `json:"mimeType"`
	Parents    []string          `json:"parents"`
	Properties map[string]string `json:"appProperties"`
	Trashed    bool              `json:"trashed"`
	Created    time.Time         `json:"createdTime"`
	Data       []byte            `json:"-"`
}

type session struct {
	file     File
	size     int
	received []byte
}

// Server guarda los archivos en memoria. Los campos exportados provocan fallos y
// se cambian con Set.
type Server struct {
	URL string

	Unavailable int    // Número de solicitudes que responderán 503.
	CutUploads  int    // Número de subidas que se cortarán a la mitad.
	CutReads    int    // Número de descargas que se cortarán a la mitad.
	LoseReplies int    // Número de subidas completas cuya respuesta se perderá.
	Reject      string // Motivo con el que se rechazan las subidas nuevas.
	RejectAfter int    // Subidas que se aceptan antes de aplicar Reject.
	Revoked     bool   // La sesión ya no es válida.
	DenyScope   bool   // El usuario desmarca el permiso.
	Corrupt     bool   // Guarda las subidas con un byte cambiado.
	DenyCopies  bool   // Rechaza copiar archivos dentro de Drive.

	mu        sync.Mutex
	files     []*File
	sessions  map[string]*session
	challenge string
	redirect  string
	next      int
	uploads   int
	server    *httptest.Server
}

// New inicia el servidor. Hay que cerrarlo con Close.
func New() *Server {
	s := &Server{sessions: map[string]*session{}}
	s.server = httptest.NewServer(http.HandlerFunc(s.handle))
	s.URL = s.server.URL
	return s
}

// Set permite cambiar los campos sin interferir con las solicitudes en curso.
func (s *Server) Set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

// Close detiene el servidor.
func (s *Server) Close() { s.server.Close() }

// Browse hace de navegador: visita la dirección y acepta los permisos.
func Browse(url string) error {
	go func() {
		if resp, err := http.Get(url); err == nil {
			_ = resp.Body.Close()
		}
	}()
	return nil
}

// Files devuelve los archivos y carpetas; los eliminados tienen Trashed.
func (s *Server) Files() []*File {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.files)
}

// Uploads devuelve cuántas subidas se han iniciado.
func (s *Server) Uploads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.uploads
}

func take(n *int) bool {
	if *n == 0 {
		return false
	}
	*n--
	return true
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func fail(w http.ResponseWriter, status int, reason string) {
	reply(w, status, map[string]any{"error": map[string]any{
		"code": status, "message": "fallo de prueba", "errors": []map[string]string{{"reason": reason}},
	}})
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.URL.Path {
	case "/auth":
		s.auth(w, r)
		return
	case "/token":
		s.token(w, r)
		return
	}
	if take(&s.Unavailable) {
		fail(w, http.StatusServiceUnavailable, "backendError")
		return
	}
	if r.Header.Get("Authorization") != "Bearer acceso" {
		fail(w, http.StatusUnauthorized, "authError")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
	switch {
	case r.URL.Path == "/drive/v3/about":
		reply(w, http.StatusOK, map[string]any{"user": map[string]string{"emailAddress": Email}})
	case r.URL.Path == "/drive/v3/files/generateIds":
		reply(w, http.StatusOK, map[string]any{"ids": []string{s.newID()}})
	case r.URL.Path == "/drive/v3/files" && r.Method == http.MethodGet:
		s.list(w, r)
	case r.URL.Path == "/drive/v3/files" && r.Method == http.MethodPost:
		s.create(w, r)
	case r.URL.Path == "/upload/drive/v3/files":
		s.startUpload(w, r)
	case strings.HasPrefix(r.URL.Path, "/session/"):
		s.receive(w, r)
	case r.Method == http.MethodPost && strings.HasSuffix(id, "/copy"):
		s.copy(w, r, strings.TrimSuffix(id, "/copy"))
	case r.Method == http.MethodPatch:
		s.patch(w, r, id)
	default:
		s.media(w, r, id)
	}
}

func (s *Server) newID() string {
	s.next++
	return fmt.Sprintf("id-%d", s.next)
}

func (s *Server) auth(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("client_id") != "cliente" || q.Get("scope") != scope || q.Get("code_challenge_method") != "S256" {
		http.Error(w, "solicitud no válida", http.StatusBadRequest)
		return
	}
	s.challenge, s.redirect = q.Get("code_challenge"), q.Get("redirect_uri")
	http.Redirect(w, r, s.redirect+"?"+url.Values{"code": {"codigo"}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	valid := r.Form.Get("client_id") == "cliente" && r.Form.Get("client_secret") == "secreto-de-cliente" && !s.Revoked
	answer := map[string]any{"access_token": "acceso", "token_type": "Bearer", "expires_in": 3600, "scope": scope}
	switch r.Form.Get("grant_type") {
	case "authorization_code":
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		valid = valid && r.Form.Get("code") == "codigo" && r.Form.Get("redirect_uri") == s.redirect &&
			base64.RawURLEncoding.EncodeToString(sum[:]) == s.challenge
		answer["refresh_token"] = "token-de-renovacion"
		if s.DenyScope {
			answer["scope"] = ""
		}
	case "refresh_token":
		valid = valid && r.Form.Get("refresh_token") == "token-de-renovacion"
	default:
		valid = false
	}
	if !valid {
		reply(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	reply(w, http.StatusOK, answer)
}

func (s *Server) find(id string) *File {
	for _, f := range s.files {
		if f.ID == id {
			return f
		}
	}
	return nil
}

func describe(f *File) map[string]any {
	d := map[string]any{"id": f.ID, "name": f.Name, "mimeType": f.MimeType, "createdTime": f.Created, "appProperties": f.Properties}
	if f.Data != nil {
		sum := sha256.Sum256(f.Data)
		d["size"], d["sha256Checksum"] = strconv.Itoa(len(f.Data)), hex.EncodeToString(sum[:])
	}
	return d
}

var (
	byParent   = regexp.MustCompile(`^'([^']+)' in parents and trashed=false$`)
	byProperty = regexp.MustCompile(`^mimeType='([^']+)' and appProperties has \{ key='([^']+)' and value='([^']+)' \} and trashed=false$`)
)

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	parent, property := byParent.FindStringSubmatch(q), byProperty.FindStringSubmatch(q)
	if parent == nil && property == nil {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	var found []map[string]any
	for _, f := range s.files {
		if f.Trashed || (parent != nil && !slices.Contains(f.Parents, parent[1])) ||
			(property != nil && (f.MimeType != property[1] || f.Properties[property[2]] != property[3])) {
			continue
		}
		found = append(found, describe(f))
	}
	// Páginas de dos elementos, para probar que se leen todas.
	start, _ := strconv.Atoi(r.URL.Query().Get("pageToken"))
	end := min(start+2, len(found))
	page := map[string]any{"files": found[start:end]}
	if end < len(found) {
		page["nextPageToken"] = strconv.Itoa(end)
	}
	reply(w, http.StatusOK, page)
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	f := &File{Created: s.now()}
	if json.NewDecoder(r.Body).Decode(f) != nil || f.ID == "" {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	if s.find(f.ID) != nil {
		fail(w, http.StatusConflict, "fileIdInUse")
		return
	}
	s.files = append(s.files, f)
	reply(w, http.StatusOK, describe(f))
}

func (s *Server) copy(w http.ResponseWriter, r *http.Request, id string) {
	source := s.find(id)
	if source == nil || source.Data == nil {
		fail(w, http.StatusNotFound, "notFound")
		return
	}
	if s.DenyCopies {
		fail(w, http.StatusForbidden, "cannotCopyFile")
		return
	}
	f := &File{Created: s.now(), Data: slices.Clone(source.Data)}
	if json.NewDecoder(r.Body).Decode(f) != nil || len(f.Parents) != 1 || s.find(f.Parents[0]) == nil {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	f.ID = s.newID()
	s.files = append(s.files, f)
	reply(w, http.StatusOK, describe(f))
}

// now devuelve fechas siempre crecientes, aunque el reloj no avance.
func (s *Server) now() time.Time {
	return time.Date(2026, 1, 1, 0, 0, len(s.files), 0, time.UTC)
}

func (s *Server) patch(w http.ResponseWriter, r *http.Request, id string) {
	f := s.find(id)
	if f == nil {
		fail(w, http.StatusNotFound, "notFound")
		return
	}
	var change struct {
		Trashed    *bool             `json:"trashed"`
		Properties map[string]string `json:"appProperties"`
	}
	_ = json.NewDecoder(r.Body).Decode(&change)
	if change.Trashed != nil {
		f.Trashed = *change.Trashed
	}
	for k, v := range change.Properties {
		if f.Properties == nil {
			f.Properties = map[string]string{}
		}
		f.Properties[k] = v
	}
	reply(w, http.StatusOK, describe(f))
}

func (s *Server) startUpload(w http.ResponseWriter, r *http.Request) {
	if s.Reject != "" && s.uploads >= s.RejectAfter {
		fail(w, http.StatusForbidden, s.Reject)
		return
	}
	u := &session{file: File{ID: s.newID()}}
	u.size, _ = strconv.Atoi(r.Header.Get("X-Upload-Content-Length"))
	if json.NewDecoder(r.Body).Decode(&u.file) != nil || len(u.file.Parents) != 1 || s.find(u.file.Parents[0]) == nil {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	s.uploads++
	s.sessions[u.file.ID] = u
	w.Header().Set("Location", s.URL+"/session/"+u.file.ID)
}

func (s *Server) receive(w http.ResponseWriter, r *http.Request) {
	u := s.sessions[strings.TrimPrefix(r.URL.Path, "/session/")]
	if u == nil {
		fail(w, http.StatusNotFound, "notFound")
		return
	}
	if done := s.find(u.file.ID); done != nil {
		reply(w, http.StatusOK, describe(done))
		return
	}
	if r.Header.Get("Content-Range") != fmt.Sprintf("bytes */%d", u.size) {
		if r.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", len(u.received), u.size-1, u.size) {
			fail(w, http.StatusBadRequest, "invalid")
			return
		}
		if take(&s.CutUploads) {
			half, _ := io.ReadAll(io.LimitReader(r.Body, r.ContentLength/2))
			u.received = append(u.received, half...)
			panic(http.ErrAbortHandler)
		}
		data, _ := io.ReadAll(r.Body)
		u.received = append(u.received, data...)
	}
	if len(u.received) < u.size {
		if len(u.received) > 0 {
			w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", len(u.received)-1))
		}
		w.WriteHeader(http.StatusPermanentRedirect)
		return
	}
	f := u.file
	f.Data, f.Created = u.received, s.now()
	if s.Corrupt {
		f.Data[0] ^= 1
	}
	s.files = append(s.files, &f)
	if take(&s.LoseReplies) {
		panic(http.ErrAbortHandler)
	}
	reply(w, http.StatusOK, describe(&f))
}

func (s *Server) media(w http.ResponseWriter, r *http.Request, id string) {
	f := s.find(id)
	if f == nil || r.URL.Query().Get("alt") != "media" {
		fail(w, http.StatusNotFound, "notFound")
		return
	}
	data, status := f.Data, http.StatusOK
	if from := r.Header.Get("Range"); from != "" {
		start, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(from, "bytes="), "-"))
		data, status = data[start:], http.StatusPartialContent
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	if take(&s.CutReads) {
		_, _ = w.Write(data[:len(data)/2])
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	}
	_, _ = w.Write(data)
}
