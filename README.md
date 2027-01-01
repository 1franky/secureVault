# SecureVault

Herramienta local-first para cifrar archivos y carpetas en Windows, macOS y Linux.

> **Estado:** en desarrollo. La CLI y la aplicación de escritorio funcionan, pero no
> deben usarse todavía como única copia de información importante.

- [Especificación técnica](SecureVault-Technical-Specification.md)
- [Instalación](docs/instalacion.md)
- [Comandos](docs/cli.md)
- [Aplicación de escritorio](docs/escritorio.md)
- [Copias en iCloud, Proton y Google Drive](docs/nube.md)
- [Arquitectura](docs/arquitectura.md)
- [Pruebas y rendimiento](docs/pruebas.md)
- [Versiones y compatibilidad](docs/versiones.md)

## Instalar

Descarga el archivo de tu sistema de la
[página de versiones](https://github.com/1franky/secureVault/releases) y sigue
[docs/instalacion.md](docs/instalacion.md). No llevan firma de Apple ni de Microsoft: la
guía explica cómo comprobarlos y abrirlos.

## Inicio rápido

```bash
go build -o bin/ ./cmd/securevault

bin/securevault key generate                 # Crea tu identidad
bin/securevault key backup -o respaldo.age   # Guárdalo en otro lugar
bin/securevault encrypt ./MisDocumentos      # Crea MisDocumentos.svault
bin/securevault verify ./MisDocumentos.svault
bin/securevault decrypt ./MisDocumentos.svault
```

## Comandos

Los ejemplos suponen que `securevault` está en tu `PATH`; si no, usa
`bin/securevault`. Todos los comandos admiten `--help`.

### Identidades

```bash
securevault key generate                        # Crea la identidad "default"
securevault key generate --name trabajo         # Crea otra con nombre
securevault key generate --file identidad.age   # En un archivo, sin usar el almacén del sistema
securevault key list                            # Muestra las guardadas
securevault key backup -o respaldo.age          # Respaldo protegido con contraseña
securevault key import respaldo.age             # Recupera un respaldo
```

### Cifrar

```bash
securevault encrypt foto.jpg                    # Crea foto.jpg.sv
securevault encrypt foto.jpg --mode password    # Con contraseña en lugar de identidad
securevault encrypt foto.jpg -o copia.sv        # Elige el destino
securevault encrypt foto.jpg --overwrite        # Reemplaza foto.jpg.sv si existe
securevault encrypt MisDocumentos               # Una carpeta crea MisDocumentos.svault
securevault encrypt MisDocumentos --mode both   # Se abre con identidad o con contraseña
```

El original nunca se modifica ni se elimina.

### Descifrar y verificar

```bash
securevault decrypt foto.jpg.sv                 # Recupera foto.jpg
securevault decrypt foto.jpg.sv -o otra.jpg     # Elige el destino
securevault decrypt MisDocumentos.svault        # Restaura en MisDocumentos-restaurado
securevault verify foto.jpg.sv                  # Comprueba sin escribir el contenido
securevault verify MisDocumentos.svault
```

### Vaults

```bash
securevault vault create MisFotos                              # Crea MisFotos.svault vacío
securevault vault add MisFotos.svault foto.jpg Viaje           # Añade archivos o carpetas
securevault vault add MisFotos.svault Viaje --replace          # Sustituye lo que ya existe
securevault vault inspect MisFotos.svault                      # Muestra el contenido
securevault vault remove MisFotos.svault Viaje/a.jpg           # Quita un elemento
securevault vault password MisFotos.svault                     # Cambia la contraseña (password y both)
securevault vault clean MisFotos.svault                        # Elimina restos de operaciones interrumpidas
securevault vault list                                         # Vaults de la carpeta actual
```

### Nube

Guarda copias de Vaults en iCloud Drive, Proton Drive, otra carpeta sincronizada o Google
Drive. Solo salen del equipo datos ya cifrados. Google Drive necesita un archivo de
credenciales la primera vez: [docs/nube.md](docs/nube.md).

```bash
securevault cloud login --client cliente.json        # La primera vez; después, sin --client
securevault cloud status                             # Muestra la cuenta conectada
securevault cloud upload MisFotos.svault             # Sube una copia
securevault cloud upload MisFotos.svault --replace   # Sustituye la copia anterior
securevault cloud list                               # Muestra las copias guardadas
securevault cloud download MisFotos -o copia.svault  # Descarga una copia
securevault cloud logout                             # Cierra la sesión en este equipo

# En una carpeta de iCloud, Proton u otro servicio, sin iniciar sesión
securevault cloud folders
securevault cloud upload MisFotos.svault --folder CARPETA
securevault cloud download MisFotos --folder CARPETA -o copia2.svault

# Copia automática; sin --folder, en Google Drive
securevault cloud auto enable MisFotos.svault --folder CARPETA
securevault cloud auto list
securevault cloud auto run                           # Pone al día todas las copias
securevault cloud auto disable MisFotos.svault --folder CARPETA
```

### Sincronizar entre equipos (experimental)

Mantiene igual un Vault en varios equipos mediante una carpeta de iCloud, Proton u otro
servicio. De momento solo desde la terminal. Conserva además una copia aparte: lo que
eliminas en un equipo se elimina en todos. Más información en
[docs/sincronizacion.md](docs/sincronizacion.md).

```bash
securevault sync start MisFotos.svault --folder CARPETA   # En el primer equipo
securevault sync join MisFotos --folder CARPETA           # En los demás; crea MisFotos.svault
securevault sync run                                      # Envía y recibe los cambios
securevault sync status MisFotos.svault                   # Equipos, conflictos y pendientes
securevault sync deleted MisFotos.svault                  # Lo eliminado en los últimos 30 días
securevault sync recover MisFotos.svault ID               # Recupera un archivo de esa lista
securevault sync forget MisFotos.svault EQUIPO            # Un equipo que ya no usas
securevault sync stop MisFotos.svault                     # Deja de sincronizar este equipo
```

### Diagnóstico

```bash
securevault doctor                              # Revisa el almacén de claves y busca temporales
securevault version
```

### Opciones frecuentes

| Opción | Función |
|---|---|
| `--identity NOMBRE` | Usa una identidad distinta de `default` |
| `--identity-file ARCHIVO` | Usa un respaldo en lugar del almacén del sistema |
| `--with identity` o `--with password` | Elige con qué abrir un Vault `both` |
| `--password-stdin` | Lee las contraseñas de la entrada estándar, para scripts |
| `--json` | Muestra el resultado en JSON |
| `--yes` | Omite la confirmación en `vault remove` y `vault clean`, y las eliminaciones grandes en `sync` |

Los códigos de salida y el resto de detalles están en [docs/cli.md](docs/cli.md).

## Aplicación de escritorio

Ofrece las mismas operaciones con ventanas, y sus archivos son compatibles con los de la
CLI:

| Pantalla | Función |
|---|---|
| **Inicio** | Resumen; arrastra aquí un archivo, una carpeta o un Vault |
| **Cifrar** | Cifra con identidad, contraseña o ambas |
| **Descifrar** | Recupera o verifica un archivo `.sv` |
| **Mis Vaults** | Crea y abre Vaults; añade, quita, restaura y verifica su contenido |
| **Nube** | Guarda y recupera copias en iCloud Drive, Proton Drive, otra carpeta o Google Drive, a mano o automáticamente |
| **Identidades** | Crea, respalda e importa identidades |

Para empezar, crea una identidad en **Identidades**, guarda su respaldo fuera del equipo
y arrastra algo a **Cifrar**. La guía completa está en
[docs/escritorio.md](docs/escritorio.md).

### Compilar y abrir

Requiere Node.js con npm 11 y, en Linux, GTK 4 y WebKitGTK.

```bash
cd desktop/frontend && npx npm@11 ci && npm run build && cd ../..
go build -tags "desktop production" -o bin/ ./cmd/securevault-desktop
bin/securevault-desktop
```

## Desarrollo

Requiere Go 1.27 o posterior. Con la configuración predeterminada, Go descarga
la versión exacta fijada en `go.mod`.

```bash
go run ./cmd/securevault version
gofmt -l .
go vet ./...
go test -race ./...
```

## Flujo de ramas

```text
feature/task-xxxx  --PR-->  develop  --PR-->  main
```

- Nadie publica directamente en `main` ni en `develop`.
- `main` solo recibe pull requests desde `develop`.
- `develop` solo recibe pull requests desde `feature/task-xxxx`, donde `xxxx`
  es el número de tarea de cuatro dígitos (por ejemplo, `feature/task-0001`).

```bash
git switch develop && git pull
git switch -c feature/task-0002
git push -u origin feature/task-0002
gh pr create --base develop
```

## Licencia

Todos los derechos reservados. Puedes ver el código en GitHub y descargar y usar gratis
los archivos de la página de versiones. No se concede permiso para copiar, modificar ni
redistribuir el código o esos archivos.

Las dependencias conservan sus propias licencias, incluidas en cada descarga como
`LICENCIAS-DE-TERCEROS.txt`.
