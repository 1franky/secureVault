package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/1franky/secureVault/internal/domain"
)

const (
	folderType  = "application/vnd.google-apps.folder"
	fileFields  = "id,name,size,sha256Checksum,mimeType,createdTime,appProperties"
	maxAttempts = 7
)

// Client accede a Google Drive con la sesión guardada.
type Client struct {
	http *http.Client
}

// Connect usa la sesión de este equipo. ctx debe durar tanto como el cliente.
func Connect(ctx context.Context) (*Client, error) {
	a, err := loadAccount()
	if err != nil {
		return nil, err
	}
	if a.RefreshToken == "" {
		return nil, domain.ErrCloudLogin
	}
	return newClient(ctx, a), nil
}

func newClient(ctx context.Context, a account) *Client {
	base := baseClient()
	source := a.config().TokenSource(context.WithValue(ctx, oauth2.HTTPClient, base), &oauth2.Token{RefreshToken: a.RefreshToken})
	return &Client{&http.Client{Transport: &oauth2.Transport{Source: source, Base: base.Transport}, CheckRedirect: noRedirects}}
}

// noRedirects evita enviar el token a otro servidor.
func noRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// baseClient detecta conexiones caídas sin limitar la duración de una transferencia.
var baseClient = sync.OnceValue(func() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = time.Minute
	t.HTTP2 = &http.HTTP2Config{SendPingTimeout: 30 * time.Second, PingTimeout: 15 * time.Second}
	return &http.Client{Transport: t, CheckRedirect: noRedirects}
})

// temporary marca un fallo que se puede reintentar.
type temporary struct {
	err error
	// progress indica que se transfirió algo y la cuenta de intentos se reinicia.
	progress bool
}

func (t *temporary) Error() string { return t.err.Error() }
func (t *temporary) Unwrap() error { return t.err }

// apiError es una respuesta de error de Google.
type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return fmt.Sprintf("Google Drive: %s (%d)", e.message, e.status) }

// retry repite fn mientras devuelva errores temporales, con esperas crecientes.
func retry(ctx context.Context, fn func() error) error {
	wait := retryWait
	for attempt := 1; ; attempt++ {
		err := fn()
		if ctx.Err() != nil && err != nil {
			return ctx.Err()
		}
		var t *temporary
		if !errors.As(err, &t) {
			return err
		}
		if t.progress {
			attempt, wait = 1, retryWait
		}
		if attempt == maxAttempts {
			return fmt.Errorf("%w: %w", domain.ErrCloudUnavailable, t.err)
		}
		select {
		case <-time.After(wait/2 + rand.N(wait)):
		case <-ctx.Done():
			return ctx.Err()
		}
		wait *= 2
	}
}

// withoutURL quita la dirección del mensaje, porque puede incluir datos de sesión.
func withoutURL(err error) error {
	// La renovación de la sesión añade otra dirección dentro de la primera.
	for {
		var u *url.Error
		if !errors.As(err, &u) {
			return err
		}
		err = u.Err
	}
}

// do envía una solicitud. Quien la llama debe cerrar la respuesta.
func (c *Client) do(ctx context.Context, method, address string, body io.Reader, size int64, header map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return nil, withoutURL(err)
	}
	if body != nil {
		req.ContentLength = size
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var refused *oauth2.RetrieveError
		if errors.As(err, &refused) && refused.Response.StatusCode < 500 && refused.Response.StatusCode != http.StatusTooManyRequests {
			return nil, fmt.Errorf("la sesión caducó o se revocó: %w", domain.ErrCloudLogin)
		}
		return nil, &temporary{err: withoutURL(err)}
	}
	if resp.StatusCode < 400 {
		return resp, nil
	}
	defer func() { _ = resp.Body.Close() }()
	return nil, readError(resp)
}

func readError(resp *http.Response) error {
	var body struct {
		Error struct {
			Message string `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
	err := &apiError{resp.StatusCode, body.Error.Message}
	if err.message == "" {
		err.message = http.StatusText(resp.StatusCode)
	}
	reason := ""
	if len(body.Error.Errors) > 0 {
		reason = body.Error.Errors[0].Reason
	}
	switch {
	case resp.StatusCode >= 500, resp.StatusCode == http.StatusTooManyRequests, resp.StatusCode == http.StatusRequestTimeout,
		reason == "rateLimitExceeded", reason == "userRateLimitExceeded":
		return &temporary{err: err}
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("%w: %w", domain.ErrCloudLogin, err)
	case reason == "storageQuotaExceeded":
		return fmt.Errorf("%w: %w", domain.ErrCloudFull, err)
	}
	return err
}

func hasStatus(err error, status int) bool {
	var e *apiError
	return errors.As(err, &e) && e.status == status
}

// call envía y recibe JSON, con reintentos: la operación debe poder repetirse.
func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	var data []byte
	if in != nil {
		var err error
		if data, err = json.Marshal(in); err != nil {
			return err
		}
	}
	return retry(ctx, func() error {
		var body io.Reader
		header := map[string]string{}
		if in != nil {
			body = bytes.NewReader(data)
			header["Content-Type"] = "application/json; charset=UTF-8"
		}
		resp, err := c.do(ctx, method, apiURL+path, body, int64(len(data)), header)
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		return decode(resp, out)
	})
}

func decode(resp *http.Response, out any) error {
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return &temporary{err: fmt.Errorf("respuesta de Google no válida: %w", withoutURL(err))}
	}
	return nil
}

// remoteFile es un archivo o carpeta de Drive.
type remoteFile struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Size       int64             `json:"size,string"`
	SHA256     string            `json:"sha256Checksum"`
	MimeType   string            `json:"mimeType"`
	Created    time.Time         `json:"createdTime"`
	Properties map[string]string `json:"appProperties"`
}

func (c *Client) list(ctx context.Context, query string) ([]remoteFile, error) {
	var all []remoteFile
	params := url.Values{"q": {query + " and trashed=false"}, "pageSize": {"1000"}, "fields": {"nextPageToken,files(" + fileFields + ")"}}
	for {
		var page struct {
			Next  string       `json:"nextPageToken"`
			Files []remoteFile `json:"files"`
		}
		if err := c.call(ctx, http.MethodGet, "/drive/v3/files?"+params.Encode(), nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Files...)
		if page.Next == "" {
			return all, nil
		}
		params.Set("pageToken", page.Next)
	}
}

// createFolder reserva primero el identificador, para que un reintento no cree dos
// carpetas. parent puede estar vacío.
func (c *Client) createFolder(ctx context.Context, name, parent string, properties map[string]string) (string, error) {
	var ids struct {
		IDs []string `json:"ids"`
	}
	if err := c.call(ctx, http.MethodGet, "/drive/v3/files/generateIds?count=1", nil, &ids); err != nil {
		return "", err
	}
	if len(ids.IDs) != 1 {
		return "", errors.New("respuesta de Google no válida")
	}
	folder := map[string]any{"id": ids.IDs[0], "name": name, "mimeType": folderType, "appProperties": properties}
	if parent != "" {
		folder["parents"] = []string{parent}
	}
	err := c.call(ctx, http.MethodPost, "/drive/v3/files?fields=id", folder, nil)
	if err != nil && !hasStatus(err, http.StatusConflict) { // 409: ya la creó un intento anterior.
		return "", err
	}
	return ids.IDs[0], nil
}

func (c *Client) patch(ctx context.Context, id string, changes map[string]any) error {
	return c.call(ctx, http.MethodPatch, "/drive/v3/files/"+url.PathEscape(id)+"?fields=id", changes, nil)
}

// trash envía a la papelera, de donde el usuario puede recuperarlo.
func (c *Client) trash(ctx context.Context, id string) error {
	return c.patch(ctx, id, map[string]any{"trashed": true})
}

// duplicate copia dentro de Drive un archivo que ya está ahí. Si no puede, devuelve
// false y hay que subirlo. Un reintento puede dejar dos iguales, lo que no afecta a la
// copia.
func (c *Client) duplicate(ctx context.Context, f remoteFile, name, parent string) bool {
	var done remoteFile
	err := c.call(ctx, http.MethodPost, "/drive/v3/files/"+url.PathEscape(f.ID)+"/copy?fields="+url.QueryEscape(fileFields),
		map[string]any{"name": name, "parents": []string{parent}}, &done)
	if err != nil {
		return false
	}
	if done.Size != f.Size || done.SHA256 != f.SHA256 {
		_ = c.trash(ctx, done.ID)
		return false
	}
	return true
}

// upload sube f, que mide size, y comprueba lo que recibió Google. Si la conexión se
// corta, continúa desde el último byte recibido.
func (c *Client) upload(ctx context.Context, f io.ReaderAt, size int64, sum, name, parent string, report func(int64)) error {
	metadata, err := json.Marshal(map[string]any{"name": name, "parents": []string{parent}})
	if err != nil {
		return err
	}
	session := ""
	var offset int64 // Lo que Google confirmó haber recibido.
	var done remoteFile
	err = retry(ctx, func() error {
		if session == "" {
			resp, err := c.do(ctx, http.MethodPost, apiURL+"/upload/drive/v3/files?uploadType=resumable&fields="+url.QueryEscape(fileFields),
				bytes.NewReader(metadata), int64(len(metadata)), map[string]string{
					"Content-Type":            "application/json; charset=UTF-8",
					"X-Upload-Content-Type":   "application/octet-stream",
					"X-Upload-Content-Length": strconv.FormatInt(size, 10),
				})
			if err != nil {
				return err
			}
			_ = resp.Body.Close()
			if session = resp.Header.Get("Location"); session == "" {
				return &temporary{err: errors.New("la subida no se pudo iniciar")}
			}
			report(-offset)
			offset = 0
		} else {
			// Tras un fallo se pregunta cuánto llegó.
			resp, err := c.do(ctx, http.MethodPut, session, nil, 0, map[string]string{"Content-Range": fmt.Sprintf("bytes */%d", size)})
			if err != nil {
				return restart(&session, err)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusPermanentRedirect { // Ya estaba completa.
				if err := decode(resp, &done); err != nil {
					return err
				}
				report(size - offset)
				offset = size
				return nil
			}
			received, err := receivedBytes(resp.Header.Get("Range"), size)
			if err != nil {
				session = ""
				return &temporary{err: err}
			}
			report(received - offset)
			offset = received
		}

		body := &countingReader{r: io.NewSectionReader(f, offset, size-offset), report: report}
		resp, err := c.do(ctx, http.MethodPut, session, body, size-offset, map[string]string{
			"Content-Range": fmt.Sprintf("bytes %d-%d/%d", offset, size-1, size),
		})
		sent := body.stop()
		if err != nil {
			report(-sent) // Se vuelve a contar cuando Google lo confirme.
			return restart(&session, err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode == http.StatusPermanentRedirect {
			report(-sent)
			received, err := receivedBytes(resp.Header.Get("Range"), size)
			return &temporary{err: errors.New("la subida quedó incompleta"), progress: err == nil && received > offset}
		}
		return decode(resp, &done)
	})
	if err != nil {
		return err
	}
	if done.Size != size || done.SHA256 != sum {
		_ = c.trash(ctx, done.ID)
		return fmt.Errorf("la copia en la nube no coincide con el original: %w", domain.ErrCorrupted)
	}
	return nil
}

// restart decide cómo seguir tras un fallo durante una subida: los rechazos de
// Google indican que esa subida caducó y hay que empezar otra.
func restart(session *string, err error) error {
	var t *temporary
	var e *apiError
	if errors.As(err, &t) || !errors.As(err, &e) || errors.Is(err, domain.ErrCloudLogin) || errors.Is(err, domain.ErrCloudFull) {
		return err
	}
	*session = ""
	return &temporary{err: err}
}

// receivedBytes interpreta la cabecera Range; vacía significa que no llegó nada.
func receivedBytes(header string, size int64) (int64, error) {
	if header == "" {
		return 0, nil
	}
	last, err := strconv.ParseInt(strings.TrimPrefix(header, "bytes=0-"), 10, 64)
	if err != nil || last < 0 || last >= size-1 {
		return 0, errors.New("respuesta de Google no válida")
	}
	return last + 1, nil
}

// countingReader informa de lo leído hasta que se llama a stop. La conexión puede
// seguir leyendo un instante después de fallar.
type countingReader struct {
	r       io.Reader
	report  func(int64)
	mu      sync.Mutex
	n       int64
	stopped bool
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.stopped {
		c.n += int64(n)
		c.report(int64(n))
	}
	return n, err
}

func (c *countingReader) stop() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopped = true
	return c.n
}

// download escribe el archivo remoto en f. Si la conexión se corta, continúa desde
// donde iba. No comprueba el contenido.
func (c *Client) download(ctx context.Context, remote remoteFile, f *os.File, report func(int64)) error {
	var offset int64
	return retry(ctx, func() error {
		header := map[string]string{}
		if offset > 0 {
			header["Range"] = fmt.Sprintf("bytes=%d-", offset)
		}
		resp, err := c.do(ctx, http.MethodGet, apiURL+"/drive/v3/files/"+url.PathEscape(remote.ID)+"?alt=media", nil, 0, header)
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		if offset > 0 && resp.StatusCode != http.StatusPartialContent { // Envía el archivo desde el principio.
			report(-offset)
			offset = 0
		}
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return err
		}
		body := &countingReader{r: io.LimitReader(resp.Body, remote.Size-offset), report: report}
		written, err := io.Copy(f, body)
		offset += written
		var local *os.PathError
		if errors.As(err, &local) {
			return err // Falló el disco, no la red.
		}
		if err == nil && offset < remote.Size {
			err = io.ErrUnexpectedEOF
		}
		if err != nil {
			return &temporary{err: withoutURL(err), progress: written > 0}
		}
		return nil
	})
}
