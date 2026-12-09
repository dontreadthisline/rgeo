package facades

import (
	"github.com/goravel/framework/contracts/config"
)

// Config 配置门面。
func Config() config.Config {
	return App().MakeConfig()
}
