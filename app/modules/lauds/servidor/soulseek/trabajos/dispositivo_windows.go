package trabajos

import "syscall"

// errCruce es el error de os.Rename entre dos volúmenes (ERROR_NOT_SAME_DEVICE).
const errCruce = syscall.Errno(17)
