package service

import "context"

// HealthChecker is implemented by storage.Store.
type HealthChecker interface {
	Ping(ctx context.Context) error
}

// PingText returns the /reply text for /ping. Database problems are reported
// in the text instead of failing the command outright.
func PingText(ctx context.Context, health HealthChecker) (string, error) {
	if err := health.Ping(ctx); err != nil {
		return "pong (db unavailable)", err
	}
	return "pong", nil
}
