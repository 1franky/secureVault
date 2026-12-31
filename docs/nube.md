# Copias en Google Drive

SecureVault puede subir y descargar Vaults completos. Es opcional: también puedes
copiar la carpeta `.svault` a mano a cualquier servicio.

## Preparar la cuenta (solo una vez)

Google exige que cada aplicación tenga un identificador propio. Créalo en tu cuenta;
es gratis:

1. Abre la [consola de Google Cloud](https://console.cloud.google.com/) y crea un
   proyecto, por ejemplo `SecureVault`.
2. En **APIs y servicios > Biblioteca**, busca **Google Drive API** y habilítala.
3. En **Google Auth Platform**, pulsa **Comenzar** y completa el nombre de la
   aplicación y tu correo. En **Público**, elige **Usuarios externos**.
4. En **Acceso a los datos**, añade el permiso
   `https://www.googleapis.com/auth/drive.file`.
5. En **Público**, pulsa **Publicar aplicación**. Si queda en modo de prueba, tendrás
   que añadirte como usuario de prueba y la sesión caducará cada 7 días.
6. En **Clientes > Crear cliente**, elige **App de escritorio** y descarga el
   archivo JSON.

Los nombres de la consola pueden variar. No subas el archivo JSON a un repositorio.
SecureVault lo guarda en el almacén de claves del sistema, así que puedes borrarlo
después de conectar todos tus equipos.

**Usa el mismo archivo en todos tus equipos.** Con un cliente de otro proyecto,
Google no muestra las copias que ya habías subido.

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
