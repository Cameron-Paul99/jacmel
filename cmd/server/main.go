package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Cameron-Paul99/jacmel/internal/auth"
	"github.com/Cameron-Paul99/jacmel/internal/config"
	"github.com/Cameron-Paul99/jacmel/internal/database"
	"github.com/Cameron-Paul99/jacmel/internal/httpserver"
	"github.com/Cameron-Paul99/jacmel/internal/story"
	"github.com/Cameron-Paul99/jacmel/internal/user"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	login, err := auth.NewService(cfg, nil)
	if err != nil {
		return err
	}
	if cfg.AuthStateSecret == "" {
		logger.Warn("AUTH_STATE_SECRET is unset; using an ephemeral secret for this process")
	}

	db, err := database.Connect(context.Background(), cfg.MongoURI)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := db.Close(closeCtx); err != nil {
			logger.Error("mongodb disconnect failed", "err", err)
		}
	}()
	logger.Info("connected to mongodb", "database", db.Name())

	users := user.NewStore(db.Database())
	stories := story.NewStore(db.Database())
	indexCtx, cancelIndexes := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelIndexes()
	if err := users.EnsureIndexes(indexCtx); err != nil {
		return err
	}
	if err := stories.EnsureIndexes(indexCtx); err != nil {
		return err
	}

	gin.SetMode(gin.ReleaseMode)

	server := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           httpserver.New(logger, login, cfg.CORSOrigins, db, users, stories, story.FFprobe{}),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", server.Addr)
		errCh <- server.ListenAndServe()
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		logger.Info("shutting down")
		return server.Shutdown(shutdownCtx)
	}
}
