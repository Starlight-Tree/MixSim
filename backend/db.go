package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultPort = "8000"
	// API が同時に張る DB の接続の上限（DB_MAX_CONNS で変える）
	defaultMaxConns = 5
	highestMaxConns = 100
)

var errMaxConns = fmt.Errorf("DB_MAX_CONNS は 1〜%d の整数にしてください", highestMaxConns)

// maxConns は DB_MAX_CONNS の値。空なら既定の値。
func maxConns(get func(string) string) (int32, error) {
	v := strings.TrimSpace(get("DB_MAX_CONNS"))
	if v == "" {
		return defaultMaxConns, nil
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n < 1 || n > highestMaxConns {
		return 0, errMaxConns
	}
	return int32(n), nil
}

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
func openReadOnlyPool(ctx context.Context, databaseURL string, limit int32) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	config.MaxConns = limit
	config.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	config.ConnConfig.RuntimeParams["statement_timeout"] = "5000"
	return pgxpool.NewWithConfig(ctx, config)
}
