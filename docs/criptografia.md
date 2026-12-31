# Decisiones criptográficas

SecureVault cifra con [`filippo.io/age`](https://pkg.go.dev/filippo.io/age)
v1.4.0 y no implementa criptografía propia. El código está en `internal/crypto`.

## Tipo de clave

Las identidades de usuario y las claves de Vault son híbridas poscuánticas
(`HybridIdentity`). age marca X25519 como obsoleto para claves nuevas porque no
resiste futuros ordenadores cuánticos, y los archivos pueden permanecer años en
la nube.

- Clave privada: empieza por `AGE-SECRET-KEY-PQ-1`.
- Clave pública: empieza por `age1pq1` y es mucho más larga que una X25519.
- No se aceptan claves X25519 ni SSH.

## Formato

| Elemento | Formato |
|---|---|
| Archivo individual `.sv` | Archivo age binario, sin envoltorio adicional |
| Objetos y manifiesto de un Vault | Archivos age cifrados para la clave de Vault |
| `keys/identity.age` | Clave privada del Vault cifrada para la identidad del usuario |
| `keys/password.age` | Clave privada del Vault cifrada con contraseña |

Al ser archivos age estándar, se pueden abrir sin SecureVault con una versión
de la herramienta `age` compatible con claves poscuánticas.

## Modo `both`

age no permite combinar una contraseña con otros destinatarios. Por eso la clave
del Vault se protege en dos archivos independientes, y cualquiera de las dos
credenciales la recupera.

## Contraseñas

Se usa el modo de contraseña de age (Scrypt):

- **Factor de trabajo 18**, el predeterminado de age: unos 256 MiB de memoria.
- **Máximo aceptado 20**, cerca de 1 GiB, para que un archivo ajeno no pueda
  exigir más memoria.

Las contraseñas nuevas deben tener al menos 12 caracteres
(`domain.CheckNewPassword`). Al abrir datos existentes solo se rechazan las
vacías.

## Errores

| Error | Significado |
|---|---|
| `ErrInvalidCredential` | La credencial no abre los datos |
| `ErrCorrupted` | Datos alterados, truncados o con otro formato |
| Error de E/S original | Falló la lectura o la escritura |

Algunas alteraciones de la cabecera no se distinguen de una credencial
incorrecta y se comunican como `ErrInvalidCredential`.

## Límites

- Al descifrar, los datos se entregan a medida que se autentican, pero un
  archivo truncado solo se detecta al final. Quien llame debe escribir en un
  temporal y publicarlo únicamente si no hay error.
- Cifrar para una clave pública no demuestra quién creó el archivo.
- Go no garantiza borrar los secretos de la memoria.
