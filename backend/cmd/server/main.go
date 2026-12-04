package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

type config struct {
	mysqlDSN     string
	uploadDir    string
	adminEmail   string
	adminPass    string
	secureCookie bool
}

func loadConfig() (config, error) {
	cfg := config{
		mysqlDSN:   os.Getenv("MYSQL_DSN"),
		uploadDir:  os.Getenv("UPLOAD_DIR"),
		adminEmail: os.Getenv("ADMIN_EMAIL"),
		adminPass:  os.Getenv("ADMIN_PASSWORD"),
	}
	if cfg.mysqlDSN == "" {
		return config{}, errors.New("MYSQL_DSN is required")
	}
	if cfg.uploadDir == "" {
		cfg.uploadDir = "bin/uploads"
	}
	if raw := os.Getenv("COOKIE_SECURE"); raw != "" {
		secure, err := strconv.ParseBool(raw)
		if err != nil {
			return config{}, errors.New("COOKIE_SECURE must be a boolean")
		}
		cfg.secureCookie = secure
	}
	if cfg.adminEmail != "" || cfg.adminPass != "" {
		cfg.adminEmail = normalizeEmail(cfg.adminEmail)
		if cfg.adminEmail == "" || cfg.adminEmail == seedEmail || !validPassword(cfg.adminPass) {
			return config{}, errors.New("set ADMIN_EMAIL to a valid address and ADMIN_PASSWORD to 8–72 bytes, or leave both unset")
		}
	}
	return cfg, nil
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "reason", err.Error())
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	startup, cancelStartup := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelStartup()
	store, err := openStore(startup, cfg.mysqlDSN)
	if err != nil {
		logOperationError(logger, "connect to MySQL", err)
		return errors.New("could not connect to MySQL")
	}
	defer store.db.Close()
	if err := store.initialize(startup, cfg.adminEmail, cfg.adminPass); err != nil {
		logOperationError(logger, "initialize database", err)
		if errors.Is(err, errAdminAlreadyAuthor) {
			return err
		}
		return errors.New("could not initialize the database")
	}
	uploads, err := openUploadStorage(cfg.uploadDir)
	if err != nil {
		logOperationError(logger, "initialize upload directory", err)
		return errors.New("could not initialize UPLOAD_DIR")
	}

	app := application{store: store, uploads: uploads, secureCookie: cfg.secureCookie, logger: logger}
	server := &http.Server{
		Addr:              ":8080",
		Handler:           app.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       35 * time.Second,
		WriteTimeout:      40 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		logger.Info("server listening", "address", server.Addr)
		serveErr <- server.ListenAndServe()
	}()
	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listen on %s: %w", server.Addr, err)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			return fmt.Errorf("shut down server: %w", err)
		}
	}
	return nil
}
