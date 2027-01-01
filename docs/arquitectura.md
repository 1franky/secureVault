# Arquitectura

La especificación completa está en
[SecureVault-Technical-Specification.md](../SecureVault-Technical-Specification.md).
Este documento describe lo que ya existe en el código. Las decisiones de cifrado
están en [criptografia.md](criptografia.md) y el manejo de archivos en
[archivos.md](archivos.md), y el formato de los Vaults en
[formato-vault.md](formato-vault.md). Los comandos se describen en
[cli.md](cli.md) y la aplicación gráfica en [escritorio.md](escritorio.md). Las
copias en la nube se explican en [nube.md](nube.md).

## Estructura actual

```text
cmd/securevault/       Punto de entrada de la CLI
cmd/securevault-desktop/  Punto de entrada de la aplicación de escritorio
adapters/cli/          Comandos, entrada de contraseñas y formatos de salida
adapters/desktop/      Servicio que usa la interfaz gráfica
desktop/frontend/      Interfaz en React y TypeScript
internal/application/  Casos de uso: cifrar, descifrar y verificar
internal/domain/       Tipos, reglas y errores de dominio
internal/crypto/       Cifrado con age, identidades y clave de Vault
internal/keys/         Identidades en el almacén del sistema y respaldos
internal/files/        Lectura y publicación segura de archivos
internal/vault/        Vaults: crear, añadir, restaurar y verificar
packaging/             Iconos, instaladores y comprobación de versiones
internal/cloud/        Copias en Google Drive y en carpetas sincronizadas
internal/autocopy/     Copias automáticas de los Vaults elegidos
internal/replica/      Fusión de cambios entre equipos
internal/syncer/       Sincronización mediante una carpeta compartida
```

Los demás paquetes de la especificación se crearán en la fase que los necesite.

## Dependencias entre capas

```text
interfaces  -->  application  -->  domain
                                     ^
infrastructure  ---------------------+
```

`domain` solo usa la biblioteca estándar. El núcleo no importa paquetes de CLI,
GUI ni nube.

## Convenciones

- **Errores:** los de dominio están en `internal/domain/errors.go`. Se añade
  contexto con `fmt.Errorf("...: %w", err)` y se comparan con `errors.Is`.
- **Datos sensibles:** ningún error o log incluye contraseñas, claves ni
  contenido de archivos.
- **Pruebas:** junto al código, en `*_test.go`, con la biblioteca estándar.
- **Idioma:** identificadores en inglés; comentarios, mensajes y documentación
  en español.

## Versiones

| Componente | Versión | Se incorpora en |
|---|---|---|
| Go | 1.27.5 | M01 |
| `filippo.io/age` | v1.4.0 | M02 |
| Cobra | v1.10.2 | M05 |
| `zalando/go-keyring` | v0.2.9 | M05 |
| `golang.org/x/term` | v0.49.0 | M05 |
| Wails | v3.2.0 | M06 |
| React | 19.3.1 | M06 |
| TypeScript | 5.9.3 | M06 |
| `golang.org/x/oauth2` | v0.38.0 | M07 |
| `golang.org/x/text` | v0.42.0 | Sincronización |

Las dependencias se añaden a `go.mod` cuando el código empieza a usarlas. `x/text` permite
reconocer nombres que macOS o Windows consideran iguales («Canción» con distinta
codificación de la «ó», o «Foto» y «foto»); la biblioteca estándar no lo ofrece.
