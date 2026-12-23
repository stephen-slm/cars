package docker

import (
	"context"
	"fmt"

	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"
)

// DaemonInfo verifies API compatibility before querying the configured daemon.
func DaemonInfo(ctx context.Context, dockerClient *client.Client) (system.Info, error) {
	if _, err := dockerClient.Ping(ctx, client.PingOptions{NegotiateAPIVersion: true}); err != nil {
		return system.Info{}, fmt.Errorf("negotiate Docker Engine API: %w", err)
	}

	result, err := dockerClient.Info(ctx, client.InfoOptions{})
	if err != nil {
		return system.Info{}, fmt.Errorf("get Docker daemon info: %w", err)
	}
	return result.Info, nil
}
