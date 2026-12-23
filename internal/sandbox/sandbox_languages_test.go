//go:build e2e

// Test suite designed to target every single language and every single
// supported implementation for that language in a way that will continue to
// allow additional new languages in the future.

package sandbox

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"compile-and-run-sandbox/internal/memory"
)

func setup(t *testing.T) *ContainerManager {
	LoadEmbeddedTestFiles()

	dockerClient, err := client.New(client.FromEnv)
	require.NoError(t, err, "docker is required")
	t.Cleanup(func() { assert.NoError(t, dockerClient.Close()) })

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	manager, err := NewSandboxContainerManager(ctx, dockerClient, 10)
	require.NoError(t, err)
	t.Cleanup(manager.Stop)
	return manager
}

func TestCompleteBasicExecution(t *testing.T) {
	manager := setup(t)

	for languageName, compiler := range Compilers {
		t.Run(fmt.Sprintf("basic execution check for %s", languageName), func(t *testing.T) {
			languageName := languageName
			compiler := compiler

			t.Parallel()

			pathingUUID := uuid.New()
			profile := manager.Profile()

			request := Request{
				ID:               uuid.New().String(),
				ExecutionProfile: &profile,
				Path:             filepath.Join(os.TempDir(), "executions", "raw", pathingUUID.String()),

				// template code that is given to the clients are the most basic
				// `should` work implementations and thus are used here in this
				// base example.
				SourceCode: mustGetCompilerTestTemplateByLanguage(t, "simple", languageName),
				Compiler:   compiler,

				// No tests are checked in this example.
				Test: nil,
			}

			id, complete, err := manager.AddContainer(context.Background(), &request)

			require.NoError(t, err)
			require.NotEmpty(t, id)

			<-complete

			result := manager.GetResponse(context.Background(), id)

			// Verify that it finished and we had no tests.
			assert.Equal(t, Finished.String(), result.Status.String(),
				"output: %s\noutput-error: %s\ncompiler: %s",
				strings.Join(result.Output, "\n"),
				strings.Join(result.OutputError, "\n"),
				strings.Join(result.CompilerOutput, "\n"),
			)

			assert.Equal(t, NoTest.String(), result.TestStatus.String())

			assert.True(t, len(result.Output) > 0)
			assert.Equal(t, "Hello, World!", result.Output[0])

			assert.NoError(t, manager.RemoveContainer(context.Background(), id, false))
		})
	}
}

func TestCompleteMultiFunctionExecution(t *testing.T) {
	manager := setup(t)

	for languageName, compiler := range Compilers {
		t.Run(fmt.Sprintf("multi-functional execution check for %s", languageName), func(t *testing.T) {
			languageName := languageName
			compiler := compiler

			t.Parallel()

			pathingUUID := uuid.New()
			profile := manager.Profile()

			request := Request{
				ID:               uuid.New().String(),
				ExecutionProfile: &profile,
				Path:             filepath.Join(os.TempDir(), "executions", "raw", pathingUUID.String()),

				// Pull the source code from a pre-generated list of possible
				// values for complex implementations. Ensuring that we wrap
				// the correct implementations if needed.
				SourceCode: mustGetCompilerTestTemplateByLanguage(t, "multi", languageName),
				Compiler:   compiler,

				// No tests are checked in this example.
				Test: nil,
			}

			id, complete, err := manager.AddContainer(context.Background(), &request)

			require.NoError(t, err)
			require.NotEmpty(t, id)

			<-complete

			result := manager.GetResponse(context.Background(), id)

			// Verify that it finished and we had no tests.
			assert.Equal(t, Finished.String(), result.Status.String(),
				"output: %s\noutput-error: %s\ncompiler: %s",
				strings.Join(result.Output, "\n"),
				strings.Join(result.OutputError, "\n"),
				strings.Join(result.CompilerOutput, "\n"),
			)

			assert.Equal(t, NoTest.String(), result.TestStatus.String())

			// assert.ould lean on a more complete output but this should do for now.
			assert.True(t, len(result.Output) > 0)
			assert.Equal(t, "Hello, World!", strings.Join(result.Output, "\n"))

			assert.NoError(t, manager.RemoveContainer(context.Background(), id, false))
		})
	}
}

func TestCompleteTimeBoundExecution(t *testing.T) {
	manager := setup(t)

	for languageName, compiler := range Compilers {
		t.Run(fmt.Sprintf("time-bound execution check for %s", languageName), func(t *testing.T) {
			languageName := languageName
			compiler := compiler

			t.Parallel()

			pathingUUID := uuid.New()

			request := Request{
				ID: uuid.New().String(),
				ExecutionProfile: &Profile{
					AutoRemove:      true,
					CodeTimeout:     time.Millisecond * 100,
					CompileTimeout:  time.Second * 10,
					ContainerMemory: memory.Gigabyte,
					ExecutionMemory: memory.Gigabyte,
				},

				Path: filepath.Join(os.TempDir(), "executions", "raw", pathingUUID.String()),

				// Pull the source code from a pre-generated list of possible
				// values for complex implementations. Ensuring that we wrap
				// the correct implementations if needed.
				SourceCode: mustGetCompilerTestTemplateByLanguage(t, "time", languageName),
				Compiler:   compiler,

				// No tests are checked in this example.
				Test: nil,
			}

			id, complete, err := manager.AddContainer(context.Background(), &request)

			require.NoError(t, err)
			require.NotEmpty(t, id)

			<-complete

			result := manager.GetResponse(context.Background(), id)

			// Verify that it finished and we had no tests.
			assert.Equal(t, TimeLimitExceeded.String(), result.Status.String(),
				"output: %s\noutput-error: %s\ncompiler: %s",
				strings.Join(result.Output, "\n"),
				strings.Join(result.OutputError, "\n"),
				strings.Join(result.CompilerOutput, "\n"),
			)

			assert.NoError(t, manager.RemoveContainer(context.Background(), id, false))
		})
	}
}

func TestCompleteMemoryBoundExecution(t *testing.T) {
	manager := setup(t)

	for languageName, compiler := range Compilers {
		t.Run(fmt.Sprintf("memory execution check for %s", languageName), func(t *testing.T) {
			languageName := languageName
			compiler := compiler

			t.Parallel()

			pathingUUID := uuid.New()

			request := Request{
				ID: uuid.New().String(),
				ExecutionProfile: &Profile{
					AutoRemove:      true,
					CodeTimeout:     time.Second * 10,
					CompileTimeout:  time.Second * 10,
					ContainerMemory: memory.Gigabyte,
					ExecutionMemory: memory.Megabyte * 50,
				},

				Path: filepath.Join(os.TempDir(), "executions", "raw", pathingUUID.String()),

				// Pull the source code from a pre-generated list of possible
				// values for complex implementations. Ensuring that we wrap
				// the correct implementations if needed.
				SourceCode: mustGetCompilerTestTemplateByLanguage(t, "memory", languageName),
				Compiler:   compiler,

				// No tests are checked in this example.
				Test: nil,
			}

			id, complete, err := manager.AddContainer(context.Background(), &request)

			require.NoError(t, err)
			require.NotEmpty(t, id)

			<-complete

			result := manager.GetResponse(context.Background(), id)

			// Verify that it finished and we had no tests.
			assert.Equal(t, MemoryConstraintExceeded.String(), result.Status.String(),
				"output: %s\noutput-error: %s\ncompiler: %s",
				strings.Join(result.Output, "\n"),
				strings.Join(result.OutputError, "\n"),
				strings.Join(result.CompilerOutput, "\n"),
			)

			assert.NoError(t, manager.RemoveContainer(context.Background(), id, false))
		})
	}
}
