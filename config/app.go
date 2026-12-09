package config

import "rgeo/app/facades"

func init() {
	config := facades.Config()
	config.Add("app", map[string]any{
		"name": config.Env("APP_NAME", "rgeo"),
		"env":  config.Env("APP_ENV", "local"),
		"debug": config.Env("APP_DEBUG", true),
		"timezone": "Asia/Shanghai",
		"key":  config.Env("APP_KEY", ""),
	})
}
