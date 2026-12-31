# Instalación

Las versiones se descargan de la
[página de versiones](https://github.com/1franky/secureVault/releases). Si todavía no hay
ninguna publicada, [compila desde el código](escritorio.md#compilar).

| Sistema | Aplicación de escritorio | Solo comandos |
|---|---|---|
| Windows 10 y 11 | `SecureVault_X.Y.Z_windows_amd64_instalador.exe` | `securevault_X.Y.Z_windows_amd64.zip` o `arm64` |
| macOS 13 o posterior | `SecureVault_X.Y.Z_macos_universal.zip` | `securevault_X.Y.Z_macos_arm64.tar.gz` (Apple Silicon) o `amd64` (Intel) |
| Ubuntu 24.04, Debian 13 o posterior | `SecureVault_X.Y.Z_linux_amd64.deb`, incluye los comandos | `securevault_X.Y.Z_linux_amd64.tar.gz` o `arm64` |

Los archivos **no tienen firma de Apple ni de Microsoft**, así que el sistema muestra una
advertencia la primera vez. Antes de aceptarla, comprueba la descarga.

## Comprobar la descarga

Con la [CLI de GitHub](https://cli.github.com/), confirma que el archivo se creó en este
repositorio:

```bash
gh attestation verify ARCHIVO --repo 1franky/secureVault
```

Si no la tienes, compara la suma con la de `SHA256SUMS.txt`. Eso detecta descargas
dañadas, pero no demuestra el origen:

```bash
shasum -a 256 ARCHIVO        # macOS
sha256sum ARCHIVO            # Linux
Get-FileHash ARCHIVO         # Windows, en PowerShell
```

## Windows

1. Abre el instalador. Si aparece «Windows protegió su PC», pulsa **Más información** y
   **Ejecutar de todas formas**.
2. Se instala solo para tu usuario y no pide permisos de administrador.

Si el instalador avisa de que falta WebView2, instálalo desde la dirección que indica.
Para desinstalar, usa **Configuración > Aplicaciones**.

## macOS

1. Descomprime el archivo y mueve **SecureVault** a **Aplicaciones**.
2. Ábrela. macOS la bloqueará: pulsa **Aceptar**.
3. En **Ajustes del Sistema > Privacidad y seguridad**, baja hasta el aviso sobre
   SecureVault y pulsa **Abrir igualmente**. Solo hace falta una vez por versión.

Para desinstalar, mueve la aplicación a la papelera.

## Linux

```bash
sudo apt install ./SecureVault_X.Y.Z_linux_amd64.deb
```

Para guardar identidades hace falta un almacén compatible con Secret Service, como GNOME
Keyring o KWallet. Para desinstalar: `sudo apt remove securevault`.

## Solo los comandos

```bash
tar -xzf securevault_X.Y.Z_linux_amd64.tar.gz
sudo mv securevault_X.Y.Z_linux_amd64/securevault /usr/local/bin/
securevault version
```

En macOS, si lo descargaste con el navegador, autorízalo antes con
`xattr -d com.apple.quarantine securevault`. En Windows, descomprime el `.zip` y ejecuta
`securevault.exe` desde esa carpeta o añádela al `PATH`.

## Después de instalar

1. Crea una identidad y **guarda su respaldo fuera del equipo**.
2. Cifra una copia de algo sin importancia y recupérala.
3. Si puedes, importa el respaldo en otro equipo y ábrelo también allí.

Los pasos están en la guía de la [aplicación](escritorio.md) y de los
[comandos](cli.md). Desinstalar no elimina Vaults ni identidades.

## Actualizar

Instala la versión nueva encima. Los datos existentes se siguen abriendo: consulta la
[política de versiones](versiones.md).
