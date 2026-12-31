# Arquitectura

La especificación completa está en
[SecureVault-Technical-Specification.md](../SecureVault-Technical-Specification.md).
Este documento describe lo que ya existe en el código. Las decisiones de cifrado
están en [criptografia.md](criptografia.md) y el manejo de archivos en
[archivos.md](archivos.md), y el formato de los Vaults en
[formato-vault.md](formato-vault.md).

## Estructura actual

```text
cmd/securevault/       CLI; por ahora solo el comando version
internal/application/  Casos de uso: cifrar y descifrar un archivo
internal/domain/       Tipos, reglas y errores de dominio
internal/crypto/       Cifrado con age, identidades y clave de Vault
internal/files/        Lectura y publicación segura de archivos
internal/vault/        Vaults: crear, añadir, restaurar y verificar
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
| Cobra | Por fijar | M05 |
| Wails v3 | Por fijar | M06 |

Las dependencias se añaden a `go.mod` cuando el código empieza a usarlas.
