package app

import "syscall"

// sandboxOverhead es la memoria del programa y de goja, aparte de la del código.
const sandboxOverhead = 256 << 20

// limitMemory pone un tope duro a la memoria de datos del proceso del sandbox (no a la
// reservada, que en Go es grande y no se usa): si el código pide un
// bloque enorme de una vez, el proceso se corta y el servicio lo informa.
func limitMemory(heap uint64) {
	if heap == 0 {
		return
	}
	limit := heap + sandboxOverhead + raceOverhead
	_ = syscall.Setrlimit(syscall.RLIMIT_DATA, &syscall.Rlimit{Cur: limit, Max: limit})
}
