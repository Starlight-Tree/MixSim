package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultPort = "8000"

func envGet(name, def string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return def
}

func port() string {
	if v := strings.TrimSpace(envGet("PORT", "")); v != "" {
		return v
	}
	return defaultPort
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// openReadOnlyPool は API 用の接続。既定では書き込みを DB 側で拒否し（例外は CreateMaterial）、長い問い合わせは打ち切る。
func openReadOnlyPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	config.MaxConns = 5
	config.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	config.ConnConfig.RuntimeParams["statement_timeout"] = "5000"
	return pgxpool.NewWithConfig(ctx, config)
}
