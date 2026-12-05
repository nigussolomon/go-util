// Command app is the go-util demo API. It wires go-error, go-auth, go-crud,
// and go-file into one Gin application.
package main

import (
	"log"

	"github.com/nigussolomon/go-util-demo/internal/app"
	"github.com/nigussolomon/go-util-demo/internal/config"
)

func main() {
	cfg := config.Load()
	db, err := app.OpenDB(cfg)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	router, err := app.New(cfg, db)
	if err != nil {
		log.Fatalf("startup: %v", err)
	}
	log.Printf("go-util demo listening on :%s", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatal(err)
	}
}
