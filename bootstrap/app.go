package bootstrap

import (
	"github.com/goravel/framework/contracts/console"
	contractsfoundation "github.com/goravel/framework/contracts/foundation"
	"github.com/goravel/framework/foundation"

	"rgeo/app/console/commands"
	"rgeo/config"
	"rgeo/routes"
)

// Boot 启动框架（skeleton 模式）。
func Boot() contractsfoundation.Application {
	return foundation.Setup().
		WithConfig(config.Boot).
		WithCommands(func() []console.Command {
			return []console.Command{
				commands.NewMigrateCommand(),
				commands.NewImportEntitiesCommand(),
				commands.NewImportAdminCommand(),
				commands.NewSelfTestCommand(),
			}
		}).
		WithRouting(func() {
			routes.Web()
		}).
		WithProviders(Providers).
		Create()
}
