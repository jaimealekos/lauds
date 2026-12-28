#!/usr/bin/env bash
# Herramientas del proyecto según la máquina; lo cargan los scripts de tools/
# con «. tools/entorno.sh» después de fijar REPO.
#   Linux: build/go y build/bin/sqlite3.
#   Windows (Bash de Git): build/go-windows y build/bin-windows/sqlite3.exe.
# Si faltan, se usan el Go y el sqlite3 del sistema.
case "$(uname -s)" in
  MINGW* | MSYS* | CYGWIN*)
    LAUDS_WINDOWS=1
    GO="$REPO/build/go-windows/bin/go.exe"
    SQLITE3_HERRAMIENTA="$REPO/build/bin-windows/sqlite3.exe"
    # El python3 de Windows suele ser el atajo de la tienda, que no funciona.
    PYTHON=python
    ;;
  *)
    LAUDS_WINDOWS=0
    GO="$REPO/build/go/bin/go"
    SQLITE3_HERRAMIENTA="$REPO/build/bin/sqlite3"
    PYTHON=python3
    ;;
esac

# Sin las copias de build/ se usan las del sistema.
[ -x "$GO" ] || GO=$(command -v go || true)
[ -x "$SQLITE3_HERRAMIENTA" ] || SQLITE3_HERRAMIENTA=$(command -v sqlite3 || true)

if [ -z "$GO" ]; then
  echo "entorno: no hay Go; instala Go 1.27 o descomprímelo en build/." >&2
  exit 1
fi

# pruebas_go <argumentos de go test>: pasa las pruebas Go del núcleo. El
# servidor es solo Linux (syscall.Flock, uid de Plex).
pruebas_go() {
  if [ "$LAUDS_WINDOWS" -eq 1 ]; then
    echo "entorno: las pruebas Go del servidor solo corren en Linux; usa --sin-pruebas o compila en Linux." >&2
    return 1
  fi
  GOFLAGS=-mod=vendor SQLITE3="$SQLITE3_HERRAMIENTA" "$GO" test "$@"
}
