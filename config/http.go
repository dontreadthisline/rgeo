package config

import (
	"github.com/goravel/framework/contracts/route"
	ginfacades "github.com/goravel/gin/facades"

	"rgeo/app/facades"
)

func init() {
	config := facades.Config()
	config.Add("http", map[string]any{
		"default": "gin",
		"drivers": map[string]any{
			"gin": map[string]any{
				"body_limit":   4096,
				"header_limit": 4096,
				"route": func() (route.Route, error) {
					return ginfacades.Route("gin"), nil
				},
			},
		},
		"url":             "http://localhost",
		"host":            config.Env("APP_HOST", "127.0.0.1"),
		"port":            config.Env("APP_PORT", "3000"),
		"request_timeout": 3,
	})
}
