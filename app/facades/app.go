// Package facades 应用级 facade（隔离框架静态入口，skeleton 模式）。
package facades

import (
	contractsfoundation "github.com/goravel/framework/contracts/foundation"
	"github.com/goravel/framework/foundation"
)

// App 根应用实例。
func App() contractsfoundation.Application {
	return foundation.App
}
