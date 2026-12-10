package main

import (
	"log"
	"net/http"
	"os"

	"github.com/Mont-AR/botear/pkg/config"
	"github.com/Mont-AR/botear/services/example"
)

func main() {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("modo %s, escuchando en %s", cfg.Mode, addr)
	log.Fatal(http.ListenAndServe(addr, example.NewHandler(cfg)))
}
