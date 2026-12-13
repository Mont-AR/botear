//go:build race

package app

// Con el detector de carreras, el proceso usa mucha más memoria propia.
const raceOverhead = 2 << 30
