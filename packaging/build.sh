#!/usr/bin/env bash
# Crea los archivos de una versión. El resultado solo depende del commit y de las
# herramientas: véase docs/versiones.md.
#
#   packaging/build.sh VERSION DESTINO linux|macos
#
# "linux" requiere Ubuntu 24.04 con libgtk-4-dev, libwebkitgtk-6.0-dev y nsis, y crea
# también lo de Windows y la CLI de todos los sistemas. "macos" requiere macOS.
set -euo pipefail

[ $# -eq 3 ] || { echo "uso: packaging/build.sh VERSION DESTINO linux|macos" >&2; exit 2; }
version=$1
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "la versión debe ser X.Y.Z" >&2; exit 2; }
mkdir -p "$2"
out=$(cd "$2" && pwd)
cd "$(dirname "$0")/.."

export SOURCE_DATE_EPOCH
SOURCE_DATE_EPOCH=$(git log -1 --format=%ct)
export LC_ALL=C TZ=UTC GOFLAGS="-trimpath -buildvcs=false"
wails=github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
nfpm=github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2
notices=LICENCIAS-DE-TERCEROS.txt

work=$(mktemp -d)
syso=cmd/securevault-desktop/rsrc_windows_amd64.syso
trap 'rm -rf "$work" "$syso"' EXIT

(cd desktop/frontend && npm ci --no-audit --no-fund && npm run build)
go run ./packaging/notices "$work/$notices"

cli() { # SISTEMA ARQUITECTURA DESTINO
  CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -ldflags "-s -w -X main.version=$version" -o "$3" ./cmd/securevault
}

desktop() { # DESTINO [OPCIONES DEL ENLAZADOR]
  # Con cgo, el identificador de compilación depende de la carpeta y la caché.
  go build -tags "desktop production" -ldflags "-s -w -buildid= -X main.version=$version ${2:-}" -o "$1" ./cmd/securevault-desktop
}

fill() { sed "s/@VERSION@/$version/g" "$1" > "$2"; }

case $3 in
linux)
  for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
    os=${target%/*} arch=${target#*/}
    dir=$work/securevault_${version}_${os/darwin/macos}_$arch
    mkdir "$dir"
    cp "$work/$notices" "$dir"
    if [ "$os" = windows ]; then
      cli "$os" "$arch" "$dir/securevault.exe"
      go run ./packaging/pack "$out/$(basename "$dir").zip" "$dir"
    else
      cli "$os" "$arch" "$dir/securevault"
      go run ./packaging/pack "$out/$(basename "$dir").tar.gz" "$dir"
    fi
  done

  # Windows
  mkdir "$work/windows"
  cp "$work/$notices" "$work/windows"
  fill packaging/windows/app.manifest "$work/app.manifest"
  fill packaging/windows/info.json "$work/info.json"
  go run $wails generate syso -arch amd64 -icon packaging/icons/icon.ico -manifest "$work/app.manifest" -info "$work/info.json" -out $syso
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 desktop "$work/windows/SecureVault.exe" "-H windowsgui"
  makensis -V2 -DVERSION="$version" -DSOURCE="$work/windows" -DOUTPUT="$out/SecureVault_${version}_windows_amd64_instalador.exe" packaging/windows/installer.nsi

  # Linux
  mkdir "$work/linux"
  cp "$work/$notices" "$work/linux"
  cli linux amd64 "$work/linux/securevault"
  desktop "$work/linux/securevault-desktop"
  VERSION=$version SOURCE=$work/linux go run $nfpm package -f packaging/linux/nfpm.yaml -p deb -t "$out/SecureVault_${version}_linux_amd64.deb"
  ;;
macos)
  export CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=13.0
  app=$work/SecureVault.app
  mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
  for arch in amd64 arm64; do
    GOARCH=$arch desktop "$work/$arch"
  done
  lipo -create -output "$app/Contents/MacOS/SecureVault" "$work/amd64" "$work/arm64"
  cp packaging/icons/icons.icns "$work/$notices" "$app/Contents/Resources"
  fill packaging/macos/Info.plist "$app/Contents/Info.plist"
  # Firma local, sin identidad: sin ella, macOS considera dañada la aplicación.
  codesign --force --sign - "$app"
  go run ./packaging/pack "$out/SecureVault_${version}_macos_universal.zip" "$app"
  ;;
*)
  echo "sistema desconocido: $3" >&2
  exit 2
  ;;
esac
ls -l "$out"
