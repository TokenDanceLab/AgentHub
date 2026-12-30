package embedded

import (
	"context"
	"errors"
)

// DemoInstance wraps an isolated demonstration sandbox and its running engine.
type DemoInstance struct {
	*Instance
	RepoPath string
	DataDir  string
	WorkID   string
}

// StartDemo launches an isolated local demonstration sandbox. Replaced by W2.
func StartDemo(_ context.Context, _ DemoOptions) (*DemoInstance, error) {
	return nil, errors.New("demo sandbox not initialized")
}
