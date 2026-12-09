package commands

import (
	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"

	"rgeo/app/facades"
	"rgeo/internal/importer"
	"rgeo/app/services"
)

// MigrateCommand rgeo:migrate 全量重建 schema。
type MigrateCommand struct{}

// NewMigrateCommand 构造。
func NewMigrateCommand() *MigrateCommand {
	return &MigrateCommand{}
}

// Signature 命令签名。
func (r *MigrateCommand) Signature() string {
	return "rgeo:migrate"
}

// Description 命令描述。
func (r *MigrateCommand) Description() string {
	return "重建 rgeo 数据库 schema（drop + create，全量重建模式）"
}

// Extend 命令扩展。
func (r *MigrateCommand) Extend() command.Extend {
	return command.Extend{Category: "rgeo"}
}

// Handle 执行。
func (r *MigrateCommand) Handle(ctx console.Context) error {
	db, err := services.DB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()

	if _, err := db.Pool().Exec(ctx, importer.SchemaDDL); err != nil {
		return err
	}
	facades.Log().Info("rgeo: schema rebuilt")
	ctx.Info("schema 重建完成（recall_entity/poi/aoi/street/addr_interp/admin/admin_cell）")
	return nil
}
