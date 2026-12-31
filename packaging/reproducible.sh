#!/usr/bin/env bash
# Compila dos veces, en carpetas distintas y sin compartir caché, y compara.
#
#   packaging/reproducible.sh VERSION DESTINO linux|macos
set -euo pipefail
mkdir -p "$2"
first=$(cd "$2" && pwd)
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'git worktree remove --force "$work/otra-copia"; chmod -R u+w "$work"; rm -rf "$work"' EXIT
git worktree add --detach "$work/otra-copia" HEAD

packaging/build.sh "$1" "$first" "$3" &
build=$!
GOCACHE=$work/cache "$work/otra-copia/packaging/build.sh" "$1" "$work/segunda" "$3"
wait $build
for f in "$work"/segunda/*; do
  cmp "$f" "$first/$(basename "$f")"
  echo "idéntico: $(basename "$f")"
done
