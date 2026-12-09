package facades

import (
	"github.com/goravel/framework/contracts/route"
)

// Route 路由门面。
func Route() route.Route {
	return App().MakeRoute()
}
