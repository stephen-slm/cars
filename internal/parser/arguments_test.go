package parser

import (
	"flag"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExecutionFlags(t *testing.T) {
	t.Setenv("WAIT_TIME_SECONDS", "17")
	t.Setenv("MAX_CONCURRENT_CONTAINERS", "3")
	args, err := parseArguments(flag.NewFlagSet(t.Name(), flag.ContinueOnError), []string{"--max-concurrent-containers=2"})
	require.NoError(t, err)
	require.Equal(t, 17, args.WaitTimeSeconds)
	require.Equal(t, 2, args.MaxConcurrentContainers)

	_, err = parseArguments(flag.NewFlagSet(t.Name(), flag.ContinueOnError), []string{"--max-concurrent-containers=0"})
	require.ErrorContains(t, err, "max-concurrent-containers must be positive")
}
