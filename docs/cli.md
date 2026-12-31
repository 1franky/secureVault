# Comandos de `securevault`

Cada comando admite `--help`.

| Comando | Función |
|---|---|
| `key generate [--name N] [--file ARCHIVO]` | Crea una identidad |
| `key list` | Muestra las identidades guardadas |
| `key backup -o ARCHIVO [--identity N]` | Crea un respaldo con contraseña |
| `key import ARCHIVO [--name N]` | Recupera un respaldo |
| `encrypt RUTA [--mode M] [-o DESTINO]` | Cifra un archivo o una carpeta |
| `decrypt RUTA [-o DESTINO]` | Descifra un archivo `.sv` o un Vault |
| `verify RUTA` | Comprueba que todo se puede recuperar |
| `vault create NOMBRE [--mode M]` | Crea un Vault vacío |
| `vault list [CARPETA]` | Muestra los Vaults de una carpeta |
| `vault inspect VAULT` | Muestra el contenido |
| `vault add VAULT RUTA... [--replace]` | Añade o sustituye elementos |
| `vault remove VAULT ELEMENTO` | Quita un elemento |
| `vault password VAULT` | Cambia la contraseña |
| `vault clean VAULT` | Elimina restos de operaciones interrumpidas |
| `cloud login [--client ARCHIVO]` | Inicia sesión en Google Drive |
| `cloud logout` | Cierra la sesión en este equipo |
| `cloud status` | Muestra la cuenta conectada |
| `cloud folders` | Muestra las carpetas de iCloud Drive y Proton Drive de este equipo |
| `cloud list [--folder CARPETA]` | Muestra las copias guardadas |
| `cloud upload VAULT [--folder CARPETA] [--replace]` | Guarda una copia de un Vault |
| `cloud download NOMBRE [--folder CARPETA] [-o DESTINO]` | Recupera una copia |
| `cloud auto enable VAULT [--folder CARPETA]` | Activa la copia automática de un Vault |
| `cloud auto disable VAULT [--folder CARPETA]` | La desactiva y conserva lo ya copiado |
| `cloud auto list` | Muestra las copias automáticas y su última fecha |
| `cloud auto run` | Pone al día todas las copias automáticas |
| `doctor [CARPETA]` | Revisa el almacén de claves y busca temporales |
| `version` | Muestra la versión |

## Protección

`--mode` admite `identity` (por defecto), `password` y `both`.

- Un archivo con `identity` o `password` produce un `.sv`.
- Una carpeta, o cualquier elemento con `both`, produce un Vault `.svault`.
- Con `both`, **cualquiera** de las dos credenciales abre los datos.

Al abrir, la credencial se elige sola. En un Vault `both` se usa la identidad y,
si no está disponible, la contraseña. `--with identity` o `--with password`
fuerza la elección.

## Identidades

Se guardan en el almacén del sistema: Llavero de macOS, Administrador de
credenciales de Windows o Secret Service en Linux. Una identidad nunca se
sobrescribe. Otros programas que se ejecuten con tu usuario podrían leerla.

Si no hay almacén, por ejemplo en un servidor:

```bash
securevault key generate --file identidad.age
securevault encrypt ./datos --identity-file identidad.age
```

**Si pierdes todas tus identidades y contraseñas, los datos no se pueden
recuperar.** Guarda un respaldo fuera del equipo y prueba a importarlo.

## Contraseñas

Nunca se aceptan como argumento. Se piden en la terminal o, con
`--password-stdin`, se leen de la entrada estándar, una por línea y en el orden
en que se pedirían. Las nuevas deben tener al menos 12 caracteres.

## Nube

Los comandos `cloud` guardan copias de Vaults ya cifrados en Google Drive o, con
`--folder`, en una carpeta sincronizada por iCloud, Proton u otro servicio. La
configuración inicial, los límites y qué puede ver Google están en [nube.md](nube.md).

`cloud auto run` sirve para programarlo en el sistema: no pide contraseñas, continúa con
las demás copias si una falla y termina con un código distinto de 0 si alguna no se hizo.
Con `--json`, cada copia indica `copied` y, si falló, `error`. Los comandos no copian nada
por su cuenta; solo lo hacen `auto run` y la aplicación abierta.

## Automatización

Con `--json`, el resultado se escribe en la salida estándar y los errores en la
de errores: `{"error":{"code":"...","message":"..."}}`. Los códigos son estables;
los mensajes pueden cambiar.

| Salida | Significado |
|---|---|
| 0 | Correcto |
| 1 | Otro error |
| 2 | Uso incorrecto, contraseña nueva o credenciales de Google no válidas |
| 3 | Credencial incorrecta o no disponible, o sin sesión en la nube |
| 4 | Datos dañados o formato no compatible |
| 5 | El destino, elemento, identidad o copia en la nube ya existe, o la copia cambió desde otro sitio |
| 6 | El Vault está en uso |
| 7 | No se encontró la ruta, el Vault, el elemento o la copia |
| 8 | Google Drive no responde o no tiene espacio, o la copia está incompleta |
| 130 | Operación cancelada |

Los comandos que eliminan datos piden confirmación; sin terminal requieren
`--yes`. `Ctrl+C` cancela sin dejar resultados a medias, y una segunda vez
termina de inmediato.
