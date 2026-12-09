package config

import "rgeo/app/facades"

// rgeo 领域配置：数据库、召回、排序参数（design §4/§6）。
func init() {
	config := facades.Config()
	config.Add("rgeo", map[string]any{
		// PostgreSQL 连接串（pgx 直连；在线热路径不走 ORM，见 README 架构说明）
		"pg_dsn": config.Env("RGEO_PG_DSN", "postgres://didi@127.0.0.1:5432/rgeo?sslmode=disable"),

		// 查询默认值
		"default_radius": 100.0, // 米
		"default_max_num": 10,
		"max_radius":      2000.0,

		// 门址插值（中国 OSM 覆盖近零，默认关闭）
		"enable_interp": false,

		// 召回参数
		"recall": map[string]any{
			"street_sample_spacing": 80.0, // 米（与导入一致，cover padding 由此推导）
			"cover_max_cells":       8,
			"max_candidates":        200,
			"aoi_min_stored_level":  8, // AOI covering 最粗 level
		},

		// 导入参数
		"import": map[string]any{
			"aoi_covering_min_level": 8,
			"aoi_covering_max_level": 15,
			"aoi_covering_max_cells": 16,
			"admin_covering_min_level": 0,
			"admin_covering_max_level": 12,
			"admin_covering_max_cells": 200,
			"admin_gcj02":              true, // DataV 边界为 GCJ02，导入期转 WGS84
		},
	})
}
