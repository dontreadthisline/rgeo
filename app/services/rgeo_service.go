// Package services 应用服务装配：从 Goravel config 构建 rgeo 领域服务。
package services

import (
	"context"
	"sync"

	"github.com/spf13/cast"

	"rgeo/app/facades"
	"rgeo/internal/rank"
	"rgeo/internal/rgeo"
	"rgeo/internal/recall"
	"rgeo/internal/storage"
)

// DSN PostgreSQL 连接串（配置驱动）。
func DSN() string {
	return facades.Config().GetString("rgeo.pg_dsn",
		"postgres://didi@127.0.0.1:5432/rgeo?sslmode=disable")
}

// ServiceConfig 领域服务配置（配置驱动）。
func ServiceConfig() rgeo.Config {
	c := facades.Config()
	return rgeo.Config{
		DefaultRadius: cast.ToFloat64(c.Get("rgeo.default_radius", 100)),
		DefaultMaxNum: c.GetInt("rgeo.default_max_num", 10),
		MaxRadius:     cast.ToFloat64(c.Get("rgeo.max_radius", 2000)),
		EnableInterp:  c.GetBool("rgeo.enable_interp", false),
		RankParams:    rank.DefaultParams(),
		Recall: recall.Config{
			StreetSampleSpacing: cast.ToFloat64(c.Get("rgeo.recall.street_sample_spacing", 80)),
			CoverMaxCells:       c.GetInt("rgeo.recall.cover_max_cells", 8),
			MaxCandidates:       c.GetInt("rgeo.recall.max_candidates", 200),
			AOIMinStoredLevel:   c.GetInt("rgeo.recall.aoi_min_stored_level", 8),
		},
	}
}

var (
	once sync.Once
	svc  *rgeo.Service
	err  error
)

// Rgeo 在线服务惰性单例。
func Rgeo() (*rgeo.Service, error) {
	once.Do(func() {
		db, e := storage.New(context.Background(), DSN())
		if e != nil {
			err = e
			return
		}
		svc = rgeo.New(db, ServiceConfig())
	})
	return svc, err
}

// DB 独立连接（导入/自检命令用，不走单例）。
func DB(ctx context.Context) (*storage.DB, error) {
	return storage.New(ctx, DSN())
}
