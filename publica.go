// Package publica lleva dentro la carpeta public para el ejecutable de Windows.
package publica

import "embed"

// Ficheros es la carpeta public entera. all: incluye lo que empieza por punto o _.
//
//go:embed all:public
var Ficheros embed.FS
