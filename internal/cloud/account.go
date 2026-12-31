// Package cloud guarda copias de Vaults en Google Drive. Solo transfiere archivos
// que ya están cifrados. Las decisiones están en docs/nube.md.
package cloud

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"

	"github.com/1franky/secureVault/internal/domain"
)

const (
	// Un servicio distinto del de las identidades, para que no se mezclen.
	keyringService = "securevault-cloud"
	keyringUser    = "google-drive"

	// scope solo da acceso a los archivos que crea la propia aplicación.
	scope = "https://www.googleapis.com/auth/drive.file"

	loginTimeout = 5 * time.Minute
)

// Variables solo para las pruebas; véase UseServerInTests.
var (
	apiURL    = "https://www.googleapis.com"
	endpoint  = oauth2.Endpoint{AuthURL: endpoints.Google.AuthURL, TokenURL: endpoints.Google.TokenURL, AuthStyle: oauth2.AuthStyleInParams}
	retryWait = time.Second
)

// UseServerInTests dirige las llamadas a un servidor de prueba. Fuera de go test
// provoca un panic.
func UseServerInTests(url string) {
	if !testing.Testing() {
		panic("cloud: UseServerInTests solo se puede usar en pruebas")
	}
	apiURL = url
	endpoint = oauth2.Endpoint{AuthURL: url + "/auth", TokenURL: url + "/token", AuthStyle: oauth2.AuthStyleInParams}
	retryWait = time.Millisecond
}

// account se guarda en el almacén de claves del sistema; nunca en un archivo.
type account struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Email        string `json:"email,omitempty"`
}

func loadAccount() (account, error) {
	var a account
	data, err := keyring.Get(keyringService, keyringUser)
	if errors.Is(err, keyring.ErrNotFound) {
		return a, nil
	}
	if err != nil {
		return a, fmt.Errorf("leer el almacén de claves del sistema: %w", err)
	}
	if err := json.Unmarshal([]byte(data), &a); err != nil {
		return account{}, nil // Datos dañados: basta con iniciar sesión de nuevo.
	}
	return a, nil
}

func (a account) save() error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if err := keyring.Set(keyringService, keyringUser, string(data)); err != nil {
		return fmt.Errorf("guardar en el almacén de claves del sistema: %w", err)
	}
	return nil
}

func (a account) config() *oauth2.Config {
	return &oauth2.Config{ClientID: a.ClientID, ClientSecret: a.ClientSecret, Endpoint: endpoint, Scopes: []string{scope}}
}

// Status describe la conexión guardada en este equipo.
type Status struct {
	// Configured indica que ya se importó el archivo de credenciales.
	Configured bool
	LoggedIn   bool
	Email      string
}

// CurrentStatus consulta el almacén del sistema, sin usar la red.
func CurrentStatus() (Status, error) {
	a, err := loadAccount()
	return Status{a.ClientID != "", a.RefreshToken != "", a.Email}, err
}

// Logout elimina la sesión de este equipo y conserva la configuración. No revoca el
// permiso en Google, porque eso cerraría también la sesión de los demás equipos.
func Logout() error {
	a, err := loadAccount()
	if err != nil || a.RefreshToken == "" {
		return err
	}
	a.RefreshToken, a.Email = "", ""
	return a.save()
}

// parseClient lee el archivo JSON que entrega la consola de Google. Las
// direcciones que contiene se ignoran: solo se usan las de Google ya conocidas.
func parseClient(data []byte) (account, error) {
	var file struct {
		Installed struct {
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
		} `json:"installed"`
	}
	if err := json.Unmarshal(data, &file); err != nil || file.Installed.ClientID == "" {
		return account{}, fmt.Errorf("el archivo no es de un cliente de tipo «App de escritorio»: %w", domain.ErrCloudClient)
	}
	return account{ClientID: file.Installed.ClientID, ClientSecret: file.Installed.ClientSecret}, nil
}

// Login inicia sesión en el navegador y devuelve el correo de la cuenta. clientFile
// es el contenido del archivo de credenciales de Google; si es nil se usa el de la
// vez anterior. openURL debe mostrar o abrir la dirección que recibe.
func Login(ctx context.Context, clientFile []byte, openURL func(string)) (string, error) {
	a, err := loadAccount()
	if err != nil {
		return "", err
	}
	if clientFile != nil {
		if a, err = parseClient(clientFile); err != nil {
			return "", err
		}
	}
	if a.ClientID == "" {
		return "", fmt.Errorf("falta el archivo de credenciales de Google: %w", domain.ErrCloudClient)
	}

	ctx, cancel := context.WithTimeoutCause(ctx, loginTimeout, fmt.Errorf("se agotó el tiempo para iniciar sesión: %w", domain.ErrCloudLogin))
	defer cancel()
	token, err := authorize(ctx, a.config(), openURL)
	if err != nil {
		if ctx.Err() != nil {
			return "", context.Cause(ctx)
		}
		return "", err
	}
	a.RefreshToken = token.RefreshToken
	var about struct {
		User struct {
			Email string `json:"emailAddress"`
		} `json:"user"`
	}
	if err := newClient(ctx, a).call(ctx, http.MethodGet, "/drive/v3/about?fields=user(emailAddress)", nil, &about); err != nil {
		return "", err
	}
	a.Email = about.User.Email
	return a.Email, a.save()
}

// authorize pide permiso en el navegador y recibe la respuesta en un puerto local.
func authorize(ctx context.Context, config *oauth2.Config, openURL func(string)) (*oauth2.Token, error) {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("esperar la respuesta de Google: %w", err)
	}
	config.RedirectURL = "http://" + listener.Addr().String()
	state, verifier := rand.Text(), oauth2.GenerateVerifier()

	answers := make(chan url.Values, 1)
	server := &http.Server{
		ReadHeaderTimeout: 10 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if r.URL.Path != "/" || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = fmt.Fprintln(w, "Ya puedes cerrar esta pestaña y volver a SecureVault.")
			select {
			case answers <- q:
			default:
			}
		}),
	}
	go func() { _ = server.Serve(listener) }()
	defer func() {
		// Da tiempo a que el navegador reciba la respuesta.
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_ = server.Shutdown(stop)
		_ = server.Close()
	}()

	// "consent" garantiza recibir un token que permita renovar la sesión.
	openURL(config.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("prompt", "consent")))

	var answer url.Values
	select {
	case answer = <-answers:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if answer.Get("code") == "" {
		return nil, fmt.Errorf("acceso no autorizado en Google: %w", domain.ErrCloudLogin)
	}
	token, err := config.Exchange(context.WithValue(ctx, oauth2.HTTPClient, baseClient()), answer.Get("code"), oauth2.VerifierOption(verifier))
	if err != nil {
		var refused *oauth2.RetrieveError
		if errors.As(err, &refused) {
			return nil, fmt.Errorf("inicio de sesión rechazado por Google (%s): %w", refused.ErrorCode, domain.ErrCloudLogin)
		}
		return nil, fmt.Errorf("%w: %w", domain.ErrCloudUnavailable, withoutURL(err))
	}
	// El usuario puede desmarcar el permiso en la pantalla de Google.
	granted, _ := token.Extra("scope").(string)
	if token.RefreshToken == "" || !slices.Contains(strings.Fields(granted), scope) {
		return nil, fmt.Errorf("no se concedió el permiso para guardar archivos: %w", domain.ErrCloudLogin)
	}
	return token, nil
}

// OpenBrowser abre url en el navegador predeterminado.
func OpenBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
