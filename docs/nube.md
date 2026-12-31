# Copias en Google Drive

SecureVault puede subir y descargar Vaults completos. Es opcional: también puedes
copiar la carpeta `.svault` a mano a cualquier servicio.

## Preparar la cuenta (solo una vez)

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

### Cuidar el archivo JSON

- **Usa el mismo en todos tus equipos.** Con un cliente de otro proyecto, Google no
  muestra las copias que ya habías subido.
- Guárdalo en un lugar seguro. SecureVault conserva los datos en el almacén de claves del
  sistema, así que no necesita el archivo después de conectar.
- No lo subas a un repositorio ni lo compartas. No da acceso a tu Drive por sí solo, pero
  permite hacerse pasar por tu aplicación.

### Si algo falla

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

## Desde la terminal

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

## Desde la aplicación de escritorio

1. En **Nube**, pulsa **Elegir archivo de credenciales** y selecciona el JSON.
   Continúa en el navegador que se abre.
2. **Subir Vault** muestra los Vaults recientes; **Elegir otro** busca una carpeta.
   No hace falta abrir el Vault. Si ya hay una copia con ese nombre, pide confirmación
   para reemplazarla.
3. **Descargar** guarda la copia donde elijas y la añade a **Mis Vaults**. Ábrela y
   pulsa **Verificar** antes de borrar otras copias.

## Recuperar en otro equipo

Necesitas tres cosas:

1. SecureVault y el mismo archivo de credenciales de Google. Sin él, descarga la
   carpeta `SecureVault/<nombre>.svault` desde la web de Drive: es un Vault normal.
2. El respaldo de tu identidad (`key import`) o la contraseña del Vault. **La nube no
   guarda ninguna de las dos.**
3. Espacio para el Vault completo.

## Qué se sube

| | |
|---|---|
| Se sube | El manifiesto y los objetos cifrados, y la clave del Vault protegida con tu identidad o contraseña |
| No se sube | Identidades, respaldos, contraseñas, la sesión de Google ni otros archivos que haya en la carpeta |
| Google puede ver | El nombre del Vault, el número de archivos, sus tamaños aproximados y las fechas |

Si el Vault usa contraseña, quien acceda a tu Drive puede intentar adivinarla sin
límite de intentos. Usa una larga o protege el Vault solo con la identidad.

## Comportamiento

- **Cada subida es una copia completa.** No hay sincronización: los cambios locales no
  se envían solos y descargar nunca modifica un Vault existente.
- **Reemplazar** sube primero la copia nueva y luego envía la anterior a la papelera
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

## Sesión

El permiso `drive.file` solo da acceso a lo que SecureVault crea. La sesión se guarda en
el almacén de claves del sistema, nunca en un archivo, y sin ese almacén la nube no está
disponible. Otros programas que se ejecuten con tu usuario podrían leerla.

`logout` solo afecta a este equipo. Para retirar el permiso en todos, elimina
SecureVault en las [conexiones de tu cuenta](https://myaccount.google.com/connections).

## Decisiones

- Se usan `net/http` y `golang.org/x/oauth2` en lugar de la biblioteca completa de
  Google: solo hacen falta unas pocas llamadas.
- No hay una interfaz común de proveedores. Se definirá al añadir el segundo, cuando se
  sepa qué comparten.
- Los comandos y la aplicación usan `internal/cloud`; las pruebas, un servidor simulado
  en `internal/cloud/cloudtest`.
