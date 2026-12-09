package facades

import (
	"github.com/goravel/framework/contracts/log"
)

// Log 日志门面。
func Log() log.Log {
	return App().MakeLog()
}
