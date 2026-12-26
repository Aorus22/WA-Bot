package handler

import "context"

// LuaRunner is the narrow script-testing contract used by HTTP handlers.
type LuaRunner interface {
	TestTrigger(ctx context.Context, pattern, script, message string) (map[string]interface{}, error)
}
