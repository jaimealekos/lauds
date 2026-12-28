#!/usr/bin/env bash
# Construye lauds.exe para Windows con su icono dentro.
#   bash tools/construir-escritorio.sh
set -euo pipefail

REPO=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
. "$REPO/tools/entorno.sh"

cd "$REPO/escritorio"

echo "construir-escritorio: pruebas en este sistema..."
"$GO" test -mod=vendor ./espejo/ .

echo "construir-escritorio: vet para Windows..."
GOOS=windows GOARCH=amd64 "$GO" vet -mod=vendor ./...

if [ ! -f lauds.ico ]; then
  echo "construir-escritorio: generando lauds.ico..."
  "$GO" run -mod=vendor ./herramientas/icono -o lauds.ico
fi

echo "construir-escritorio: recurso del icono..."
"$GO" run -mod=vendor github.com/akavel/rsrc -ico lauds.ico -arch amd64 -o rsrc_windows_amd64.syso

echo "construir-escritorio: compilando lauds.exe..."
mkdir -p "$REPO/build/escritorio"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 "$GO" build -mod=vendor -trimpath \
  -ldflags "-s -w -H windowsgui" -o "$REPO/build/escritorio/lauds.exe" .

echo "construir-escritorio: hecho: build/escritorio/lauds.exe"
