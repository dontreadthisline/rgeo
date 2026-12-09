package commands

import (
	"strconv"

	"github.com/spf13/cast"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"

	"rgeo/app/facades"
	"rgeo/app/services"
	"rgeo/internal/geo"
	"rgeo/internal/importer"
)

// ImportEntitiesCommand rgeo:import 导入 ndjson 实体（pipeline 产物）。
type ImportEntitiesCommand struct{}

// NewImportEntitiesCommand 构造。
func NewImportEntitiesCommand() *ImportEntitiesCommand {
	return &ImportEntitiesCommand{}
}

// Signature 命令签名。
func (r *ImportEntitiesCommand) Signature() string {
	return "rgeo:import"
}

// Description 命令描述。
func (r *ImportEntitiesCommand) Description() string {
	return "导入 ndjson 实体（pois/addrs/streets/aois/interps.ndjson，全量）"
}

// Extend 命令扩展。
func (r *ImportEntitiesCommand) Extend() command.Extend {
	return command.Extend{
		Category: "rgeo",
		Flags: []command.Flag{
			&command.StringFlag{
				Name:  "dir",
				Usage: "ndjson 目录（默认 data/entities）",
				Value: "data/entities",
			},
		},
	}
}

// Handle 执行。
func (r *ImportEntitiesCommand) Handle(ctx console.Context) error {
	dir := ctx.Instance().String("dir")
	db, err := services.DB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()

	c := facades.Config()
	cfg := importer.EntitiesConfig{
		StreetSampleSpacing: cast.ToFloat64(c.Get("rgeo.recall.street_sample_spacing", 80)),
		AOICovering: geo.CoverOptions{
			MinLevel: c.GetInt("rgeo.import.aoi_covering_min_level", 8),
			MaxLevel: c.GetInt("rgeo.import.aoi_covering_max_level", 15),
			MaxCells: c.GetInt("rgeo.import.aoi_covering_max_cells", 16),
		},
	}
	st, err := importer.ImportEntities(ctx, db.Pool(), dir, cfg)
	if err != nil {
		return err
	}
	ctx.Info("实体导入完成:")
	ctx.Line("  POI       " + strconv.Itoa(st.POIs))
	ctx.Line("  门址点    " + strconv.Itoa(st.Addrs))
	ctx.Line("  街道      " + strconv.Itoa(st.Streets))
	ctx.Line("  AOI       " + strconv.Itoa(st.AOIs))
	ctx.Line("  插值段    " + strconv.Itoa(st.Interps))
	ctx.Line("  召回行    " + strconv.Itoa(st.RecallRows))
	return nil
}
