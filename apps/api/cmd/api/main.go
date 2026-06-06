package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/openedt/openedt/internal/config"
	"github.com/openedt/openedt/internal/dbmigrate"
	"github.com/openedt/openedt/internal/httpapi"
	"github.com/openedt/openedt/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.LoadAPI()
	if strings.EqualFold(cfg.AuthMode, "oidc") && (cfg.OIDCIssuer == "" || cfg.OIDCAudience == "") {
		logger.Error("oidc auth requires OPENEDT_OIDC_ISSUER and OPENEDT_OIDC_AUDIENCE")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.MigrationTimeout)
	defer cancel()

	var st store.GraphStore
	if cfg.DatabaseURL == "" {
		logger.Warn("DATABASE_URL is not set; using in-memory store for development only")
		st = store.NewMemoryStore()
	} else {
		result, err := dbmigrate.ApplyURL(ctx, cfg.DatabaseURL)
		if err != nil {
			logger.Error("apply database migrations", "error", err)
			os.Exit(1)
		}
		if len(result.Applied) > 0 {
			logger.Info("database_migrations_applied", "count", len(result.Applied), "current_version", result.CurrentVersion)
		}
		sqlStore, err := store.OpenSQL(ctx, cfg.DatabaseURL)
		if err != nil {
			logger.Error("open database", "error", err)
			os.Exit(1)
		}
		defer sqlStore.Close()
		st = sqlStore
	}

	handler, err := httpapi.NewChecked(cfg, st, logger)
	if err != nil {
		logger.Error("configure API", "error", err)
		os.Exit(1)
	}
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
	}

	logger.Info("openedt_api_starting", "addr", cfg.HTTPAddr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("api stopped", "error", err)
		os.Exit(1)
	}
}
