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

### Varios archivos a la vez

Un Vault cifra, verifica y restaura hasta 8 archivos a la vez, sin pasar del número de
núcleos. Cada archivo sigue procesándose en orden, así que uno solo no va más rápido.

Comparación con la versión que los procesaba de uno en uno, el 1 de enero de 2027 en el
mismo Mac. Es el mejor tiempo de tres rondas alternadas con el equipo muy cargado: sirve
para comparar las dos columnas, no con la tabla anterior, que es previa a este cambio.

| Operación | De uno en uno | Hasta 8 a la vez |
|---|---|---|
| Añadir 16 archivos de 16 MiB | 1,94 s | 0,83 s |
| Verificarlos | 1,25 s | 0,28 s |
| Restaurarlos | 2,03 s | 0,86 s |
| Añadir 300 archivos de 10 KiB | 2,83 s | 2,33 s |
| Verificarlos | 0,18 s | 0,09 s |
| Restaurarlos | 2,70 s | 1,46 s |

Con archivos pequeños se gana menos al escribir porque manda la confirmación en el disco.
Confirmar los nombres una vez por carpeta, y no con cada archivo, reduce esa espera. Mejor
tiempo de nueve rondas alternadas el mismo día, con el equipo menos cargado:

| Operación, ya con 8 a la vez | Por archivo | Por carpeta |
|---|---|---|
| Añadir 300 archivos de 10 KiB | 1,27 s | 0,79 s |
| Restaurarlos | 1,11 s | 0,67 s |

```bash
go test -run '^$' -bench Vault -benchtime 2x ./internal/vault
```

## Sin comprobar

- Una cuenta real de Google Drive, en la CI.
- Los diálogos nativos y el arrastre de archivos, que no se automatizan.
- Windows en ARM64 y Linux en ARM64: solo se compila la CLI.
