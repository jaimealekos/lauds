#!/usr/bin/env bash
# Compila lauds (núcleo y módulos Go), prepara el ffmpeg de BtbN y construye la
# imagen de los motores (lauds-motores) con sus etiquetas y el tar.gz para desplegar.
set -euo pipefail

REPO=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$REPO"
. "$REPO/tools/entorno.sh"

FFMPEG_URL="https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/autobuild-2026-12-17-12-44/ffmpeg-n9.1-54-gc04ebf51dc-linux64-gpl-9.1.tar.xz"
FFMPEG_SHA256="a1ca783619386ba677bc751b77d3835588e7f8a501004ca20d3fb241f8c9d3e6"
FFMPEG_TAR="build/descargas/ffmpeg.tar.xz"
FFMPEG_DIR="build/ffmpeg-btbn"
FFMPEG_WIN_URL="https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/autobuild-2026-12-17-12-44/ffmpeg-n9.1-54-gc04ebf51dc-win64-gpl-9.1.zip"
FFMPEG_WIN_SHA256="2de2a51d93a7379c41c71b55397342415a4934b28599e8781797ede58ead6dd6"
FFMPEG_WIN_ZIP="build/descargas/ffmpeg-win64.zip"
FFMPEG_WIN_DIR="build/ffmpeg-btbn-win64"
SIN_PRUEBAS=0
SIN_MOTORES=0

for arg in "$@"; do
  case "$arg" in
    --sin-pruebas)
      SIN_PRUEBAS=1
      ;;
    --sin-motores)
      SIN_MOTORES=1
      ;;
    *)
      echo "construir: opción desconocida: $arg (uso: tools/construir.sh [--sin-pruebas] [--sin-motores])" >&2
      exit 1
      ;;
  esac
done

trap 'rm -f build/lauds.tmp build/motores.tar.gz.tmp build/estacion-pruebas' EXIT

if [ "$SIN_MOTORES" -eq 0 ] && ! command -v docker >/dev/null 2>&1; then
  echo "construir: no hay docker en esta máquina; compila los motores en servidor o usa --sin-motores para compilar solo el núcleo y conservar build/motores.tar.gz." >&2
  exit 1
fi

# build/ guarda el Go y otras herramientas; su go.mod lo saca del módulo lauds
# para que «go build ./...» no recorra la distribución de Go.
mkdir -p build
[ -f build/go.mod ] || printf 'module lauds_build_excluido\n' > build/go.mod

echo "construir: compilando el núcleo..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 "$GO" build -trimpath -o build/lauds.tmp ./cmd/lauds

if [ "$SIN_PRUEBAS" -eq 0 ]; then
  echo "construir: pruebas del núcleo..."
  pruebas_go ./...
  echo "construir: pruebas de la web..."
  node core/web/pruebas/ejecutar.js
fi

if [ "$SIN_MOTORES" -eq 0 ]; then
  if [ ! -f "$FFMPEG_TAR" ]; then
    echo "construir: bajando ffmpeg de BtbN..."
    mkdir -p build/descargas
    if ! curl -fL --retry 2 -o "$FFMPEG_TAR" "$FFMPEG_URL"; then
      rm -f "$FFMPEG_TAR"
      echo "construir: no se pudo descargar $FFMPEG_URL. Las compilaciones de BtbN caducan (404): elige otra versión y actualiza FFMPEG_URL y FFMPEG_SHA256 en tools/construir.sh." >&2
      exit 1
    fi
  fi

  echo "construir: comprobando el SHA-256 de $FFMPEG_TAR..."
  if ! printf '%s  %s\n' "$FFMPEG_SHA256" "$FFMPEG_TAR" | sha256sum -c - >/dev/null 2>&1; then
    echo "construir: el SHA-256 de $FFMPEG_TAR no coincide con FFMPEG_SHA256 ($FFMPEG_SHA256); corrige el fichero o las constantes antes de seguir." >&2
    exit 1
  fi

  if [ ! -f "$FFMPEG_DIR/ffmpeg" ] || [ ! -f "$FFMPEG_DIR/ffprobe" ]; then
    echo "construir: extrayendo ffmpeg y ffprobe..."
    mkdir -p "$FFMPEG_DIR"
    tar -xJf "$FFMPEG_TAR" -C "$FFMPEG_DIR" --strip-components=2 --wildcards '*/bin/ffmpeg' '*/bin/ffprobe'
    chmod +x "$FFMPEG_DIR/ffmpeg" "$FFMPEG_DIR/ffprobe"
  else
    echo "construir: build/ffmpeg-btbn ya tiene ffmpeg y ffprobe."
  fi

  if [ ! -f "$FFMPEG_WIN_ZIP" ]; then
    echo "construir: bajando ffmpeg win64 de BtbN..."
    mkdir -p build/descargas
    if ! curl -fL --retry 2 -o "$FFMPEG_WIN_ZIP" "$FFMPEG_WIN_URL"; then
      rm -f "$FFMPEG_WIN_ZIP"
      echo "construir: no se pudo descargar $FFMPEG_WIN_URL. Las compilaciones de BtbN caducan (404): elige otra versión y actualiza FFMPEG_WIN_URL y FFMPEG_WIN_SHA256 en tools/construir.sh." >&2
      exit 1
    fi
  fi

  echo "construir: comprobando el SHA-256 de $FFMPEG_WIN_ZIP..."
  if ! printf '%s  %s\n' "$FFMPEG_WIN_SHA256" "$FFMPEG_WIN_ZIP" | sha256sum -c - >/dev/null 2>&1; then
    echo "construir: el SHA-256 de $FFMPEG_WIN_ZIP no coincide con FFMPEG_WIN_SHA256 ($FFMPEG_WIN_SHA256); corrige el fichero o las constantes antes de seguir." >&2
    exit 1
  fi

  if [ ! -f "$FFMPEG_WIN_DIR/ffmpeg.exe" ] || [ ! -f "$FFMPEG_WIN_DIR/ffprobe.exe" ]; then
    echo "construir: extrayendo ffmpeg.exe y ffprobe.exe..."
    mkdir -p "$FFMPEG_WIN_DIR"
    if command -v unzip >/dev/null 2>&1; then
      unzip -jo "$FFMPEG_WIN_ZIP" '*/bin/ffmpeg.exe' '*/bin/ffprobe.exe' -d "$FFMPEG_WIN_DIR" >/dev/null
    else
      temporal=$(mktemp -d)
      python3 -m zipfile -e "$FFMPEG_WIN_ZIP" "$temporal"
      for miembro in "$temporal"/*/bin/ffmpeg.exe "$temporal"/*/bin/ffprobe.exe; do
        if [ ! -f "$miembro" ]; then
          rm -rf "$temporal"
          echo "construir: no se encontró $miembro dentro de $FFMPEG_WIN_ZIP" >&2
          exit 1
        fi
        cp -f "$miembro" "$FFMPEG_WIN_DIR/"
      done
      rm -rf "$temporal"
    fi
    for herramienta in ffmpeg.exe ffprobe.exe; do
      if [ ! -f "$FFMPEG_WIN_DIR/$herramienta" ]; then
        echo "construir: no se extrajo $herramienta de $FFMPEG_WIN_ZIP; comprueba el contenido del zip y su SHA-256." >&2
        exit 1
      fi
    done
  else
    echo "construir: build/ffmpeg-btbn-win64 ya tiene ffmpeg.exe y ffprobe.exe."
  fi

  echo "construir: construyendo la imagen lauds-motores..."
  docker build -f deploy/motores/Dockerfile \
    -t lauds-motores:latest \
    .

  echo "construir: guardando la imagen en build/motores.tar.gz..."
  docker save lauds-motores:latest | gzip -1 > build/motores.tar.gz.tmp

  if [ "$SIN_PRUEBAS" -eq 0 ]; then
    echo "construir: pruebas de descargas dentro de la imagen..."
    docker run --rm -w /app/descargas lauds-motores:latest python3 -m pytest -q
    echo "construir: pruebas de compresión dentro de la imagen..."
    if [ -n "${ESTACION_BIN:-}" ]; then
      install -m 755 "$ESTACION_BIN" build/estacion-pruebas
      docker run --rm -w /app/compresion \
        -v "$PWD/build/estacion-pruebas:/opt/estacion:ro" -e ESTACION_BIN=/opt/estacion \
        lauds-motores:latest python3 -m pytest -q tests
    else
      echo "construir: sin ESTACION_BIN, se saltan las pruebas que hablan con la estación GPU."
      docker run --rm -w /app/compresion lauds-motores:latest python3 -m pytest -q tests
    fi
    echo "construir: pruebas de reproducción dentro de la imagen..."
    docker run --rm -w /app/reproduccion lauds-motores:latest python3 -m pytest -q tests
  fi

else
  echo "construir: --sin-motores: se conserva build/motores.tar.gz tal como está."
fi

mv -f build/lauds.tmp build/lauds
if [ "$SIN_MOTORES" -eq 0 ]; then
  mv -f build/motores.tar.gz.tmp build/motores.tar.gz
fi

echo "construir: hecho: build/lauds, lauds-motores:latest y build/motores.tar.gz"
