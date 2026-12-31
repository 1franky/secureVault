# Aplicación de escritorio

Interfaz gráfica para las mismas operaciones que la [CLI](cli.md). Los archivos
y Vaults son intercambiables entre ambas, y comparten las identidades del
almacén de claves del sistema.

## Compilar

Requiere Go, Node.js 22 o 24 (con npm 11) y las herramientas de cada sistema:

| Sistema | Requisitos |
|---|---|
| macOS | Xcode Command Line Tools |
| Windows | WebView2, incluido en Windows 11 |
| Linux | `gcc`, `pkg-config`, GTK 4 y WebKitGTK 6.0 (en Ubuntu 24.04, `libgtk-4-dev` y `libwebkitgtk-6.0-dev`) |

```bash
cd desktop/frontend && npm ci && npm run build && cd ../..
go build -tags "desktop production" -o bin/ ./cmd/securevault-desktop
bin/securevault-desktop
```

En Windows, añade `-ldflags "-H windowsgui"` para que no se abra una consola.
Los instaladores y la firma corresponden a M08.

La etiqueta `desktop` separa la aplicación del resto: sin ella, `go build ./...`
y `go test ./...` no necesitan Node.js ni las bibliotecas gráficas.

## Estructura

```text
cmd/securevault-desktop/  Ventana y registro del servicio en Wails
adapters/desktop/         Servicio que usa la interfaz; no depende de Wails
desktop/frontend/src/     Interfaz en React y TypeScript
desktop/frontend/bindings/  Código generado a partir del servicio; no se edita
```

Al cambiar los métodos o tipos de `adapters/desktop`, vuelve a generar el código:

```bash
go run github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0 generate bindings -clean -ts -i -names \
  -f "-tags desktop" -d desktop/frontend/bindings ./cmd/securevault-desktop
```

La CI comprueba que esté al día. Las pruebas de la interfaz se ejecutan con
`npm test` en `desktop/frontend`.

## Comportamiento

- **Nunca sobrescribe el destino.** Si ya existe, hay que elegir otro nombre.
- **Los originales no se modifican ni se eliminan.**
- Quitar o reemplazar un elemento de un Vault pide confirmación.
- Solo hay un Vault abierto a la vez. Se cierra al salir de «Mis Vaults» o tras
  10 minutos sin uso.
- Cancelar una operación no deja resultados a medias.
- La lista de Vaults recientes guarda solo sus rutas, en `SecureVault/recent.json`
  dentro de la carpeta de configuración del usuario. Quitar uno de la lista no
  elimina el Vault.

## Seguridad

- La interfaz no accede a la red ni carga contenido externo: la política de
  contenido solo permite los archivos incluidos en la aplicación.
- Las claves privadas no llegan a la interfaz. Las contraseñas pasan de la
  interfaz a Go para usarse y no se guardan.
- El registro de Wails está desactivado, porque puede incluir los argumentos de
  las llamadas.
- La aplicación no registra si existe un respaldo de cada identidad; solo
  recuerda la necesidad de crearlo.
