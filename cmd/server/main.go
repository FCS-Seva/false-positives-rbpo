package main

import (
	"context"
	"encoding/hex"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/FCS-Seva/false-positives-rbpo/internal/api"
	"github.com/FCS-Seva/false-positives-rbpo/internal/database"
)

func main() {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Fatal("set DATABASE_URL")
	}
	signingKey, err := hex.DecodeString(os.Getenv("JWT_SIGNING_KEY"))
	if err != nil || len(signingKey) != 32 {
		log.Fatal("JWT_SIGNING_KEY must encode 32 random bytes as 64 hex characters")
	}
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	host, _, err := net.SplitHostPort(addr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil {
		log.Fatal("LISTEN_ADDR must use an IP address and port")
	}
	if !ip.IsLoopback() && os.Getenv("ALLOW_NON_LOOPBACK_LISTEN") != "1" {
		log.Fatal("LISTEN_ADDR must use a loopback IP unless ALLOW_NON_LOOPBACK_LISTEN=1")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	db, err := database.Open(ctx, url)
	cancel()
	if err != nil {
		log.Fatal("database connection failed")
	}
	defer db.Close()
	handler, err := api.New(db, signingKey)
	if err != nil {
		log.Fatal("JWT authentication setup failed")
	}
	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-done
		shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = srv.Shutdown(shutdown)
	}()
	log.Print("API starting")
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal("HTTP server failed")
	}
	<-shutdownDone
}
