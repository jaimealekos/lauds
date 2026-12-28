#!/usr/bin/env bash
# Monta en build/web la carpeta que sirve el núcleo (core.web_dir): el armazón
# en la raíz, sus textos en core/i18n y la web de cada módulo en <id>/.
#   bash tools/montar-web.sh
set -euo pipefail

REPO=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$REPO"
DESTINO="build/web"

rm -rf "$DESTINO"
mkdir -p "$DESTINO/core/i18n"
tar -C core/web --exclude=./pruebas -cf - . | tar -xf - -C "$DESTINO"
cp -R core/web/i18n/. "$DESTINO/core/i18n/"
for modulo_web in modules/*/web; do
  id_modulo=$(basename "$(dirname "$modulo_web")")
  mkdir -p "$DESTINO/$id_modulo"
  tar -C "$modulo_web" --exclude=./pruebas -cf - . | tar -xf - -C "$DESTINO/$id_modulo"
done

echo "montar-web: hecho: $DESTINO"
