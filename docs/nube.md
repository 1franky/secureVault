# Copias en la nube

SecureVault puede guardar copias de Vaults ya cifrados en dos sitios. Es opcional:

- **[Una carpeta sincronizada](#icloud-proton-u-otra-carpeta)**, como la de iCloud Drive o
  Proton Drive. No necesita configuración; la aplicación de cada servicio la sube.
- **[Google Drive](#google-drive)**, directamente, sin instalar su aplicación.

Las copias se hacen a mano o con la [copia automática](#copia-automática).

## iCloud, Proton u otra carpeta

En la aplicación, abre **Nube > iCloud, Proton u otra carpeta** y elige la carpeta. Si
iCloud Drive o Proton Drive están instalados, aparecen como sugerencia. Después usa
**Guardar copia** y **Recuperar**.

En la terminal, los mismos comandos aceptan `--folder`:

```bash
securevault cloud folders                                     # Carpetas de iCloud y Proton de este equipo
securevault cloud upload MisFotos.svault --folder CARPETA     # Guarda una copia
securevault cloud upload MisFotos.svault --folder CARPETA --replace   # La actualiza
securevault cloud list --folder CARPETA                       # Copias guardadas
securevault cloud download MisFotos --folder CARPETA          # Crea MisFotos.svault aquí
```

**Qué se guarda.** `MisFotos.svault`, que es un Vault normal y también se puede abrir ahí
mismo, y `MisFotos.svault.copia.json`, con la lista de archivos, sus tamaños y sus sumas
SHA-256. No contiene nombres ni datos del contenido.

**Al actualizar** solo se escribe lo que cambió, y lo que quitaste del Vault también se
quita de la copia. Si se interrumpe, la copia sigue siendo un Vault válido; repite la
operación para completarla. Las dos copias se leen enteras para compararlas, así que el
servicio puede tener que descargar los archivos que haya liberado del disco.

**Si ya hay otro Vault con ese nombre**, o si cambió su única credencial, la copia anterior
no se elimina: pasa a llamarse `MisFotos (anterior FECHA).svault`. Si cambiaste la
contraseña porque alguien la conocía, elimina tú esa copia.

**«Incompleta» en otro equipo** suele significar que el servicio aún no ha descargado todos
los archivos. Espera a que termine; hasta entonces no se puede recuperar.

**SecureVault no sabe si el servicio ya subió la copia.** Compruébalo en su aplicación antes
de borrar otras.

iCloud Drive se ha probado en macOS con archivos liberados del disco. Proton Drive e iCloud
para Windows todavía no se han probado.

## Copia automática

Mantiene al día la copia de los Vaults que elijas. Está desactivada al principio.

En la aplicación, abre **Nube**, elige el destino y pulsa **Activar para un Vault**. En la
terminal:

```bash
securevault cloud auto enable MisFotos.svault --folder CARPETA   # Sin --folder, en Google Drive
securevault cloud auto list                                      # Copias activadas y última fecha
securevault cloud auto run                                       # Las pone todas al día ahora
securevault cloud auto disable MisFotos.svault --folder CARPETA  # Conserva lo ya copiado
```

La aplicación y los comandos comparten la configuración.

**Cuándo copia.** Mientras la aplicación está abierta: al iniciarla, unos segundos después
de cada cambio que hagas en ella y cada 10 minutos por si hubo cambios desde la terminal.
Si la cierras antes, lo pendiente se copia la próxima vez. Con la aplicación cerrada no se
copia nada, salvo que programes `cloud auto run` en tu sistema.

**Va en un solo sentido**, del equipo a la copia: nunca modifica tu Vault. No sincroniza
equipos entre sí; para eso está la [sincronización](sincronizacion.md), aún experimental.

**Lo que quites del Vault también se quita de la copia.** En Google Drive, la copia anterior
va a la papelera; en una carpeta, solo se puede recuperar si el servicio lo permite. La
copia automática no sustituye a una copia aparte de lo que no quieras perder.

**Si la copia cambió desde otro sitio**, o ya había otra con ese nombre, no se toca y
aparece un aviso. Puedes recuperarla aparte para ver qué contiene, o pulsar **Reemplazar
copia** (`cloud upload --replace`) para que quede igual que tu Vault.

**Si el Vault se mueve o se elimina**, la copia se conserva y se muestra el error.

**Si falla**, por ejemplo sin conexión, se muestra el motivo y se reintenta cada 5 minutos.
**Nube** aparece marcada en el menú mientras haya copias sin hacer.

Puedes seguir usando el Vault: si lo modificas en la aplicación durante una copia, esta se
interrumpe y se retoma después. Un comando que lo modifique en ese momento puede responder
que el Vault está en uso; repítelo al terminar.

## Google Drive

SecureVault puede subir y descargar Vaults completos sin otra aplicación.

### Preparar la cuenta (solo una vez)

Google exige que cada aplicación tenga un identificador propio. Se crea en tu cuenta,
es gratis y termina con la descarga de un **archivo JSON de credenciales**, que es el que
pide SecureVault. Los nombres de la consola pueden variar.

**1. Crea el proyecto.** Abre la [consola de Google Cloud](https://console.cloud.google.com/)
y crea uno, por ejemplo `SecureVault`. Comprueba arriba que quede seleccionado.

**2. Habilita Drive.** En **APIs y servicios > Biblioteca**, busca **Google Drive API** y
pulsa **Habilitar**.

**3. Configura la aplicación.** En **Google Auth Platform**, pulsa **Comenzar** y completa
el nombre y tu correo. En **Público**, elige **Usuarios externos**. El logotipo no hace
falta: Google solo lo muestra después de una verificación.

**4. Añade el permiso.** En **Acceso a los datos**, añade solo
`https://www.googleapis.com/auth/drive.file`. Otros permisos de
Drive dan más acceso y pueden exigir verificación.

**5. Autoriza tu cuenta.** En **Público**, elige una opción:

| | Modo de prueba | Publicar aplicación |
|---|---|---|
| Qué hacer | Añade tu cuenta en **Usuarios de prueba** | Pulsa **Publicar aplicación** |
| Quién puede entrar | Solo las cuentas añadidas | Cualquiera que tenga tu archivo JSON |
| Duración de la sesión | 7 días; después hay que volver a conectar | No caduca a los 7 días |

Empieza por el modo de prueba. Si más adelante publicas la aplicación, conecta de nuevo
para obtener una sesión que no caduque a los 7 días.

**Para uso personal no hace falta solicitar la verificación de Google**: `drive.file` no es
un permiso sensible, y verificarla solo sirve para mostrar su nombre y logotipo.

**6. Descarga el archivo.** En **Clientes > Crear cliente**, elige **App de escritorio**,
no «Aplicación web». Pulsa **Crear** y, en la ventana que aparece, **Descargar JSON**. Se
llama `client_secret_….json`. Hazlo en ese momento: es posible que después no puedas volver
a obtenerlo y tengas que crear otro cliente en el mismo proyecto.

**7. Conecta** desde la [terminal](#desde-la-terminal) o la
[aplicación](#desde-la-aplicación-de-escritorio). En el navegador, elige la cuenta
autorizada. Si aparece «Google no ha verificado esta aplicación», pulsa **Continuar**, o
**Configuración avanzada > Ir a SecureVault**: la aplicación es la que acabas de crear tú.

#### Cuidar el archivo JSON

- **Usa el mismo en todos tus equipos.** Con un cliente de otro proyecto, Google no
  muestra las copias que ya habías subido.
- Guárdalo en un lugar seguro. SecureVault conserva los datos en el almacén de claves del
  sistema, así que no necesita el archivo después de conectar.
- No lo subas a un repositorio ni lo compartas. No da acceso a tu Drive por sí solo, pero
  permite hacerse pasar por tu aplicación.

#### Si algo falla

| Qué aparece | Qué hacer |
|---|---|
| `Error 403: access_denied` en el navegador | Añade en **Usuarios de prueba** la misma cuenta con la que entras |
| Google rechaza la verificación | No la necesitas. Vuelve al modo de prueba y añade tu cuenta |
| «el archivo no es de un cliente de tipo «App de escritorio»» | Crea el cliente con ese tipo y descarga su JSON |
| «inicio de sesión rechazado por Google (invalid_client)» | El cliente se eliminó o cambió: descarga un JSON nuevo del mismo proyecto |
| «no se concedió el permiso para guardar archivos» | Conecta de nuevo y deja marcada la casilla de Drive |
| Google indica que Drive API no está habilitada | Repite el paso 2, espera unos minutos y conecta de nuevo |
| «la sesión caducó o se revocó» | Conecta de nuevo. Si ocurre cada 7 días, estás en modo de prueba |
| No aparecen copias que ya habías subido | Conecta con la misma cuenta y el mismo proyecto de Google |

### Desde la terminal

```bash
securevault cloud login --client cliente.json   # La primera vez; abre el navegador
securevault cloud login                         # Las siguientes
securevault cloud status                        # Cuenta conectada

securevault cloud upload MisFotos.svault             # Sube una copia
securevault cloud upload MisFotos.svault --replace   # Sustituye la copia anterior
securevault cloud list                               # Copias guardadas
securevault cloud download MisFotos                  # Crea MisFotos.svault aquí
securevault cloud download MisFotos -o otra.svault
securevault verify MisFotos.svault                   # Comprueba que se puede recuperar

securevault cloud logout                        # Cierra la sesión en este equipo
```

`login` recibe la respuesta en un puerto local, por lo que el navegador debe estar en
el mismo equipo.

### Desde la aplicación de escritorio

1. En **Nube**, pulsa **Elegir archivo de credenciales** y selecciona el JSON.
   Continúa en el navegador que se abre.
2. **Guardar copia** muestra los Vaults recientes; **Elegir otro** busca una carpeta.
   No hace falta abrir el Vault. Si ya hay una copia con ese nombre, pide confirmación
   para reemplazarla.
3. **Recuperar** guarda la copia donde elijas y la añade a **Mis Vaults**. Ábrela y
   pulsa **Verificar** antes de borrar otras copias.

### Recuperar en otro equipo

Necesitas tres cosas:

1. SecureVault y el mismo archivo de credenciales de Google. Sin él, descarga la
   carpeta `SecureVault/<nombre>.svault` desde la web de Drive: es un Vault normal.
2. El respaldo de tu identidad (`key import`) o la contraseña del Vault. **La nube no
   guarda ninguna de las dos.**
3. Espacio para el Vault completo.

### Qué se sube

| | |
|---|---|
| Se sube | El manifiesto y los objetos cifrados, y la clave del Vault protegida con tu identidad o contraseña |
| No se sube | Identidades, respaldos, contraseñas, la sesión de Google ni otros archivos que haya en la carpeta |
| Google puede ver | El nombre del Vault, el número de archivos, sus tamaños aproximados y las fechas |

Si el Vault usa contraseña, quien acceda a tu Drive puede intentar adivinarla sin
límite de intentos. Usa una larga o protege el Vault solo con la identidad.

### Comportamiento

- **Cada copia está completa.** Al reemplazarla, los archivos que no cambiaron se copian
  dentro de Drive, sin volver a subirlos. Descargar nunca modifica un Vault existente.
- **Reemplazar** prepara primero la copia nueva y luego envía la anterior a la papelera
  de Drive, donde Google la conserva 30 días.
- **Subidas interrumpidas:** la copia aparece como incompleta y no se puede descargar.
  Repite la misma subida y se aprovecha lo que ya había llegado.
- **Descargas interrumpidas:** no dejan nada en el destino y vuelven a empezar.
- Los fallos de red se reintentan durante aproximadamente un minuto, y cada archivo
  continúa desde donde se cortó.
- Cada archivo se compara con la suma SHA-256 que calcula Google. Eso detecta errores
  de transferencia; `verify` demuestra además que el contenido es auténtico.
- No se detecta que alguien reponga en Drive una copia antigua completa.
- Las copias se eliminan desde la web de Drive. No cambies los archivos de dentro.
- No subas el mismo Vault desde dos equipos a la vez.

### Sesión

El permiso `drive.file` solo da acceso a lo que SecureVault crea. La sesión se guarda en
el almacén de claves del sistema, nunca en un archivo, y sin ese almacén la nube no está
disponible. Otros programas que se ejecuten con tu usuario podrían leerla.

`logout` solo afecta a este equipo. Para retirar el permiso en todos, elimina
SecureVault en las [conexiones de tu cuenta](https://myaccount.google.com/connections).

## Decisiones

- Se usan `net/http` y `golang.org/x/oauth2` en lugar de la biblioteca completa de
  Google: solo hacen falta unas pocas llamadas.
- Google Drive y la carpeta comparten la interfaz `cloud.Store`, que usan los comandos y la
  aplicación.
- iCloud y Proton se usan mediante su carpeta local: no piden credenciales a SecureVault y
  sirve cualquier servicio que funcione igual.
- El índice de una copia está fuera del Vault y no forma parte de su formato.
- La copia automática (`internal/autocopy`) compara una huella del manifiesto y las claves
  con la de la última copia. Así detecta cambios sin abrir el Vault ni pedir credenciales.
- Las pruebas de Google Drive usan un servidor simulado en `internal/cloud/cloudtest`.
