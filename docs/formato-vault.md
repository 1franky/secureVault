# Formato de Vault, versión 1

El código está en `internal/vault`. Todos los archivos cifrados son archivos age
estándar.

```text
MisFotos.svault/
├── manifest.sv           Manifiesto cifrado para la clave de Vault
├── lock                  Bloqueo entre procesos; vacío
├── keys/
│   ├── identity.age      Clave de Vault para la identidad (identity y both)
│   └── password.age      Clave de Vault con contraseña (password y both)
└── objects/
    └── <id>.sv           Un archivo cifrado para la clave de Vault
```

## Manifiesto

JSON en UTF-8, cifrado:

```json
{
  "version": 1,
  "vault_id": "32 caracteres hexadecimales",
  "entries": [
    {"path": "Fotos", "type": "dir", "modified": "2020-01-01T00:00:00Z"},
    {
      "path": "Fotos/a.jpg",
      "type": "file",
      "modified": "2020-01-01T00:00:00Z",
      "object": "32 caracteres hexadecimales",
      "size": 1234,
      "sha256": "del contenido original",
      "executable": true
    }
  ]
}
```

- Las rutas son relativas, usan `/` y cada directorio aparece antes que su
  contenido.
- Los identificadores de objeto son aleatorios: no revelan nombre ni contenido.
- `sha256` une cada ruta con su objeto y permite detectar objetos
  intercambiados. Está dentro del manifiesto cifrado.

## Decisiones

| Tema | Decisión |
|---|---|
| Enlaces simbólicos y archivos especiales | No se guardan ni se siguen; se informa de cada uno |
| Fechas | Se conserva la de modificación |
| Permisos | Solo se conserva el de ejecución; lo restaurado es accesible solo para el usuario |
| Carpetas y archivos vacíos | Se conservan |
| Archivos duplicados | Se guardan por separado, sin deduplicar |
| Archivo que cambia mientras se cifra | Falla toda la operación y el Vault queda como estaba |
| Nombre ya existente en el Vault | Se rechaza, salvo que se pida reemplazarlo; entonces se vuelve a cifrar completo |
| Destino de restauración | No debe existir; aparece solo si se recuperó todo |

## Compatibilidad

Una versión distinta de 1 se rechaza sin modificar nada. También se rechazan los
campos desconocidos, porque se perderían al reescribir el manifiesto. Cualquier
cambio del formato requiere aumentar la versión y definir su migración.

## Interrupciones

Los objetos se escriben y sincronizan primero; después se reemplaza el
manifiesto de una vez y, por último, se eliminan los objetos que sobran. Si el proceso se corta antes, el Vault conserva su estado
anterior y quedan objetos sin referencia, que se pueden limpiar.

La limpieza no debe ser automática: si un servicio de nube repone un manifiesto
anterior, esos objetos pueden ser los archivos más recientes.

## Límites

- El número de objetos, su tamaño aproximado y sus fechas de creación son
  visibles para quien tenga acceso al Vault.
- No se detecta la sustitución del Vault completo por una versión anterior.
- El bloqueo protege entre procesos de un mismo equipo, no entre equipos que
  compartan la carpeta mediante un servicio de nube.
- Los nombres que el sistema de destino no admite, o que solo se distinguen por
  mayúsculas en un sistema que no las diferencia, impiden restaurar. Nunca se
  sobrescribe un archivo con otro.
- El manifiesto se carga en memoria, con un máximo de 256 MiB.
