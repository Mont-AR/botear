//go:build !linux

package app

// limitMemory no hace nada fuera de Linux; el servicio corre en contenedores Linux.
func limitMemory(uint64) {}
