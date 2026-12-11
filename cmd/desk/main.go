package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yunusemrekayadev/grant-review-desk/internal/desk"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	if command == "probe" {
		client := &http.Client{Timeout: 3 * time.Second}
		response, err := client.Get("http://127.0.0.1:8080/api/health")
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("health status %d", response.StatusCode)
		}
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	poolConfig, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	poolConfig.MaxConns = 10
	poolConfig.ConnConfig.ConnectTimeout = 5 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return err
	}
	defer pool.Close()
	store := &desk.Store{Pool: pool}
	switch command {
	case "seed":
		return store.Seed(ctx, os.Getenv("DESK_DEMO_PASSWORD"))
	case "create-user":
		return store.CreateUser(ctx, os.Getenv("DESK_USER_EMAIL"), os.Getenv("DESK_USER_NAME"),
			os.Getenv("DESK_USER_PASSWORD"), os.Getenv("DESK_USER_ROLE"))
	case "prepare", "serve":
	default:
		return errors.New("usage: desk [serve|prepare|seed|create-user|probe]")
	}
	objects, err := desk.NewObjects(ctx)
	if err != nil {
		return err
	}
	if command == "prepare" {
		prepare, done := context.WithTimeout(ctx, 45*time.Second)
		defer done()
		if err = store.Migrate(prepare); err != nil {
			return err
		}
		return objects.Ensure(prepare)
	}
	root := os.Getenv("DESK_STATIC_DIR")
	if root == "" {
		root = "public"
	}
	server, err := desk.NewServer(store, objects, os.DirFS(root))
	if err != nil {
		return err
	}
	httpServer := &http.Server{Addr: ":8080", Handler: server.Handler(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 20 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, done := context.WithTimeout(context.Background(), 8*time.Second)
		defer done()
		_ = httpServer.Shutdown(shutdown)
	}()
	log.Print("Grant Review Desk listening on :8080")
	if err = httpServer.ListenAndServe(); errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
