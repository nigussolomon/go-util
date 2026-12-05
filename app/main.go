// Command app is the go-util demo API. It wires go-error, go-auth, go-crud,
// and go-file into one Gin application.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nigussolomon/go-util-demo/internal/app"
	"github.com/nigussolomon/go-util-demo/internal/config"
)

func main() {
	cfg := config.Load()
	db, err := app.OpenDB(cfg)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	router, shutdown, err := app.New(cfg, db)
	if err != nil {
		log.Fatalf("startup: %v", err)
	}
	// Drain the async audit buffer and any other background workers on exit.
	defer func() { _ = shutdown() }()

	srv := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: router,
	}

	// Serve in the background; the main goroutine waits for a termination signal
	// and then shuts the server down gracefully (in-flight requests complete
	// within the timeout instead of being cut off).
	go func() {
		log.Printf("go-util demo listening on :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("shutdown signal received; draining in-flight requests")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}
