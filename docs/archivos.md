# Manejo de archivos

El código está en `internal/files` y los casos de uso en `internal/application`.

## Garantías

- El original nunca se modifica ni se elimina.
- El resultado se escribe en un temporal junto al destino, se sincroniza y solo
  entonces recibe su nombre definitivo.
- Si algo falla o se cancela, se elimina el temporal y el destino queda como
  estaba.
- No se sobrescribe un destino existente sin autorización, aunque lo cree otro
  proceso mientras se trabaja.
- Si el tamaño o la fecha del original cambian durante la operación, se
  descarta el resultado (`ErrSourceChanged`).
- La memoria usada no depende del tamaño del archivo.

## Comportamiento

- **Permisos:** el resultado solo es accesible para el usuario (`0600`). En
  Windows se heredan los permisos del directorio.
- **Metadatos:** no se conservan permisos ni fechas del original en archivos
  individuales.
- **Enlaces simbólicos:** se sigue el del origen, porque el usuario lo eligió.
  Un enlace en el destino nunca se sigue ni se reemplaza.
- **Archivos especiales:** solo se aceptan archivos regulares.
- **Cancelación:** se comprueba en cada lectura. Derivar la clave de una
  contraseña no se puede interrumpir y tarda alrededor de un segundo.

## Límites

- Si el proceso termina a la fuerza o se corta la energía, puede quedar un
  temporal `.securevault-*.tmp`. Al descifrar, ese temporal contiene datos sin
  cifrar.
- En sistemas de archivos sin enlaces duros, como exFAT, un corte justo al
  publicar puede dejar un archivo vacío con el nombre de destino.
