//go:build !windows

package trabajos

import "syscall"

// errCruce es el error de os.Rename entre dos volúmenes (EXDEV).
const errCruce = syscall.EXDEV
