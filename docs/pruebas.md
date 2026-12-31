# Pruebas y rendimiento

## Qué se comprueba

| Comprobación | Windows | macOS | Linux | Cuándo |
|---|---|---|---|---|
| Pruebas de Go con detector de carreras | Sí | Sí | Sí | Cada pull request |
| Abrir datos de referencia del formato 1 | Sí | Sí | Sí | Cada pull request |
| Compilar la aplicación de escritorio | Sí | Sí | Sí | Cada pull request |
| Fuzzing breve, linter y vulnerabilidades conocidas | — | — | Sí | Cada pull request |
| Dos compilaciones idénticas byte a byte | Desde Linux | Sí | Sí | Cada versión |
| Instalar y abrir la aplicación | Sí | Sí | Sí | Cada versión |
| Recuperar lo cifrado en los otros dos sistemas | Sí | Sí | Sí | Cada versión |

Las de «cada versión» también se ejecutan en los pull requests que cambian el
empaquetado.

## Seguridad

- **Alteraciones:** cambiar, cortar o intercambiar datos cifrados produce un error, nunca
  contenido incorrecto. El fuzzing modifica bytes al azar de un archivo cifrado.
- **Manifiestos hostiles:** no pueden escribir fuera del destino ni leer objetos fuera del
  Vault. El fuzzing busca rutas que escapen.
- **Secretos:** no aparecen en mensajes, registros ni representaciones de depuración.
- **Dependencias:** `govulncheck` analiza el código en cada pull request.

Para un fuzzing más largo:

```bash
go test -run '^$' -fuzz FuzzParseManifest -fuzztime 10m ./internal/vault
go test -run '^$' -fuzz FuzzDecrypt -fuzztime 10m ./internal/crypto
```

## Recuperación

- **Interrupciones:** al matar el proceso mientras añade archivos, el Vault conserva su
  estado anterior y `vault clean` elimina los restos.
- **Entre sistemas:** `packaging/recovery.sh` cifra una carpeta con acentos y archivos
  vacíos, y la restaura en otro sistema con la identidad y con la contraseña.
- **Copias en la nube:** las subidas y descargas cortadas se reanudan y se comprueban con
  SHA-256. Se prueban contra un servidor simulado.

## Rendimiento

Medido en un Mac con Apple M2 y SSD interno el 30 de diciembre de 2026, con datos
aleatorios y una identidad respaldada en archivo. Son mediciones únicas, orientativas.

| Operación | Tiempo | Memoria máxima |
|---|---|---|
| Cifrar 1 GiB | 7,2 s | 263 MiB |
| Verificar 1 GiB | 5,9 s | 263 MiB |
| Descifrar 1 GiB | 8,6 s | 263 MiB |
| Cifrar una carpeta de 2000 archivos de 10 KiB | 21,3 s | 438 MiB |
| Verificar esa carpeta | 1,6 s | 410 MiB |
| Restaurarla | 19,4 s | 411 MiB |

Casi toda la memoria es de Scrypt, que usa 256 MiB para proteger la contraseña del
respaldo; no crece con el tamaño del archivo. Con muchos archivos pequeños, la mayor
parte del tiempo se va en confirmar cada uno en el disco, que es lo que permite
sobrevivir a un corte.

El cifrado por sí solo alcanza unos 530 MB/s en ese equipo:

```bash
go test -run '^$' -bench . ./internal/crypto
```

## Sin comprobar

- Una cuenta real de Google Drive, en la CI.
- Los diálogos nativos y el arrastre de archivos, que no se automatizan.
- Windows en ARM64 y Linux en ARM64: solo se compila la CLI.
