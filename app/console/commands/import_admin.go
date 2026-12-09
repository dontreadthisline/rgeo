package commands

import (
	"strconv"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"

	"rgeo/app/facades"
	"rgeo/app/services"
	"rgeo/internal/geo"
	"rgeo/internal/importer"
)

// ImportAdminCommand rgeo:admin 导入 DataV 行政区划 GeoJSON。
type ImportAdminCommand struct{}

// NewImportAdminCommand 构造。
func NewImportAdminCommand() *ImportAdminCommand {
	return &ImportAdminCommand{}
}

// Signature 命令签名。
func (r *ImportAdminCommand) Signature() string {
	return "rgeo:admin"
}

// Description 命令描述。
func (r *ImportAdminCommand) Description() string {
	return "导入 DataV 行政区划 GeoJSON（GCJ02 导入期转 WGS84，含 covering 预计算）"
}

// Extend 命令扩展。
func (r *ImportAdminCommand) Extend() command.Extend {
	return command.Extend{
		Category: "rgeo",
		Flags: []command.Flag{
			&command.StringFlag{
				Name:  "file",
				Usage: "GeoJSON FeatureCollection 文件路径（默认 data/admin/admin.geojson）",
				Value: "data/admin/admin.geojson",
			},
			&command.BoolFlag{
				Name:  "gcj02",
				Usage: "输入是否为 GCJ02 坐标（默认按配置 rgeo.import.admin_gcj02）",
			},
		},
	}
}

// Handle 执行。
func (r *ImportAdminCommand) Handle(ctx console.Context) error {
	file := ctx.Instance().String("file")
	c := facades.Config()
	cfg := importer.DefaultAdminConfig()
	cfg.Covering = geo.CoverOptions{
		MinLevel: c.GetInt("rgeo.import.admin_covering_min_level", 0),
		MaxLevel: c.GetInt("rgeo.import.admin_covering_max_level", 12),
		MaxCells: c.GetInt("rgeo.import.admin_covering_max_cells", 200),
	}
	if ctx.Instance().IsSet("gcj02") {
		cfg.GCJ02 = ctx.Instance().Bool("gcj02")
	} else {
		cfg.GCJ02 = c.GetBool("rgeo.import.admin_gcj02", true)
	}

	db, err := services.DB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()

	st, err := importer.ImportAdmin(ctx, db.Pool(), file, cfg)
	if err != nil {
		return err
	}
	ctx.Info("行政区导入完成:")
	ctx.Line("  行政区      " + strconv.Itoa(st.AdminRows))
	ctx.Line("  covering 行 " + strconv.Itoa(st.AdminCells))
	return nil
}
