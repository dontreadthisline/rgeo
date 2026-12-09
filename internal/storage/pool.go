// Package storage 管理 PostgreSQL 连接池与全部 SQL（pgx 直连，B-tree 前缀扫描主路径）。
package storage

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DB pgx 连接池封装。
type DB struct {
	pool *pgxpool.Pool
}

// New 建立连接池并 Ping。
func New(ctx context.Context, dsn string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 16
	cfg.MinConns = 2
	cfg.MaxConnLifetime = time.Hour
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool: pool}, nil
}

// Pool 暴露原生池（导入器 COPY 使用）。
func (d *DB) Pool() *pgxpool.Pool {
	return d.pool
}

// Close 关闭池。
func (d *DB) Close() {
	if d.pool != nil {
		d.pool.Close()
	}
}
