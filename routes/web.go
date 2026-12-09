package routes

import (
	"rgeo/app/facades"
	"rgeo/app/http/controllers"
)

// Web 注册 HTTP 路由。
func Web() {
	reverseController := controllers.NewReverseController()

	facades.Route().Get("/v1/reverse", reverseController.Reverse)
	facades.Route().Get("/healthz", reverseController.Healthz)
}
