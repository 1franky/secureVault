# Versiones

## De la aplicación

Se usa `X.Y.Z`. Mientras `X` sea 0, un cambio de `Y` puede modificar comandos u opciones;
las notas de la versión lo indican. `Z` solo corrige errores.

## Del formato

El formato tiene su propia versión, independiente de la aplicación. Hoy es la **1** y
está descrito en [formato-vault.md](formato-vault.md).

- **Compatibilidad hacia atrás:** toda versión publicada debe abrir, verificar y
  restaurar los datos de cualquier versión publicada antes. No se retira la lectura de un
  formato.
- **Compatibilidad hacia adelante:** una versión antigua rechaza un formato que no conoce,
  sin modificarlo, y pide actualizar.
- **Cuándo cambia:** al añadir, quitar o reinterpretar cualquier campo o archivo del
  Vault, o al cambiar el cifrado. No hay cambios menores compatibles.
- **Migración:** nunca es automática ni ocurre al abrir. Debe pedirla el usuario, crear un
  Vault nuevo, verificarlo y conservar el anterior.
- **Garantía:** `internal/application/testdata` contiene datos creados con cada formato y
  la CI los abre en los tres sistemas. Esos datos no se regeneran ni se eliminan. Un
  formato nuevo añade los suyos.

Los archivos `.sv` son archivos age estándar y no dependen de esta versión: también los
abre la herramienta `age`. Así, los datos se pueden recuperar sin SecureVault; véase
[criptografia.md](criptografia.md).

## Publicar una versión

1. Fusiona `develop` en `main` con la CI en verde.
2. Crea la etiqueta sobre `main`:

   ```bash
   git switch main && git pull
   git tag -a v0.1.0 -m "SecureVault 0.1.0"
   git push origin v0.1.0
   ```

3. El flujo **Release** compila dos veces, compara los resultados, instala y abre la
   aplicación en cada sistema y comprueba que lo cifrado en uno se recupera en los otros.
   Si algo falla, no publica nada.
4. Deja un **borrador** con los archivos, `SHA256SUMS.txt` y las atestaciones. Revísalo y
   publícalo desde GitHub.

Una etiqueta publicada no se mueve: si hay un error, se publica otra versión.

## Reproducir una versión

El resultado solo depende del commit y de las herramientas: Go está fijado en `go.mod`, y
las dependencias en `go.sum` y `package-lock.json`. Se eliminan las rutas locales y las
fechas salen del commit.

```bash
git switch --detach v0.1.0
packaging/build.sh 0.1.0 dist linux     # En Ubuntu 24.04; crea también lo de Windows y la CLI
packaging/build.sh 0.1.0 dist macos     # En macOS
sha256sum dist/*
```

La CLI y la aplicación de Windows se compilan sin herramientas de C. Las aplicaciones de
macOS y Linux, el instalador y el `.deb` dependen además de las versiones de Xcode, GCC,
las bibliotecas del sistema y NSIS: para obtener los mismos bytes hay que usar las mismas,
que figuran en el registro del flujo.

`packaging/reproducible.sh` hace la comprobación: compila dos veces, en carpetas distintas
y sin compartir caché, y compara byte a byte.
