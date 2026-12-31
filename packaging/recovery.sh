#!/usr/bin/env bash
# Comprueba que lo cifrado en un sistema se recupera en otro.
#
#   packaging/recovery.sh create SECUREVAULT ARCHIVO.tar
#   packaging/recovery.sh check SECUREVAULT ARCHIVO.tar...
set -euo pipefail
action=$1
sv=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
shift 2
password='contraseña de prueba'
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

sums() { if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }
run() { printf '%s\n%s\n' "$password" "$password" | "$sv" "$@" --password-stdin; }

case $action in
create)
  mkdir -p "$work/datos/original/Año 2026/niño"
  cd "$work/datos"
  printf 'áéíóú ñ\n' > 'original/Año 2026/niño/canción.txt'
  : > original/vacío.txt
  head -c 5000000 /dev/urandom > original/foto.raw
  head -c 65536 /dev/urandom > original/limite.bin
  run key generate --file identidad.age
  run encrypt original --mode both --identity-file identidad.age -o ambas.svault
  run encrypt original/foto.raw --identity-file identidad.age -o identidad.sv
  run encrypt original/foto.raw --mode password -o clave.sv
  # Se comparan sumas porque tar puede cambiar la codificación de los nombres.
  (cd original && find . -type f -print0 | xargs -0 bash -c 'if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi' _ > ../sumas.txt)
  (cd original && sums foto.raw | sed 's/foto.raw/foto1/' && sums foto.raw | sed 's/foto.raw/foto2/') > sumas-foto.txt
  rm -r original
  tar -cf "$work/datos.tar" -C "$work" datos
  cd "$OLDPWD"
  cp "$work/datos.tar" "$1"
  ;;
check)
  for archive in "$@"; do
    dir=$work/$(basename "$archive" .tar)
    mkdir "$dir"
    tar -xf - -C "$dir" < "$archive"
    (
      cd "$dir/datos"
      run verify ambas.svault --identity-file identidad.age
      run decrypt ambas.svault --with identity --identity-file identidad.age -o con-identidad
      run decrypt ambas.svault --with password -o con-clave
      run decrypt identidad.sv --identity-file identidad.age -o foto1
      run decrypt clave.sv -o foto2
      for d in con-identidad con-clave; do
        (cd $d/original && sums -c ../../sumas.txt)
        [ "$(find $d -type f | wc -l)" -eq 4 ]
      done
      sums -c sumas-foto.txt
      # Un solo byte cambiado se debe detectar.
      printf 'X' | dd of=clave.sv bs=1 seek=100000 conv=notrunc 2>/dev/null
      if run verify clave.sv; then echo "no se detectó la alteración" >&2; exit 1; fi
    )
    echo "correcto: $(basename "$archive")"
  done
  ;;
esac
