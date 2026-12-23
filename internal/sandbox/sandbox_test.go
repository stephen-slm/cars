//go:build e2e

package sandbox

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/suite"
)

// mustGetCompilerTemplateByLanguage will return the language compiler template
// for the given provided language or panic.
func mustGetCompilerTemplateByLanguage(language string) string {
	if template, ok := CompilerTemplate[strings.ToLower(language)]; ok {
		return template
	}

	panic("language compiler template does not exist for language: " + language)
}

type SandboxSuite struct {
	ctx context.Context
	suite.Suite
	manager *ContainerManager

	request Request
}

func (s *SandboxSuite) SetupTest() {
	LoadEmbeddedTemplateFiles()
	LoadEmbeddedTestFiles()

	dockerClient, dockerErr := client.New(client.FromEnv)
	s.Require().NoError(dockerErr, "docker is required")
	t := s.T()
	t.Cleanup(func() {
		if err := dockerClient.Close(); err != nil {
			t.Error(err)
		}
	})

	s.ctx = context.Background()
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	s.manager, dockerErr = NewSandboxContainerManager(ctx, dockerClient, 10)
	s.Require().NoError(dockerErr)
	t.Cleanup(s.manager.Stop)

	profile := s.manager.Profile()
	s.request = Request{
		ID:               uuid.New().String(),
		ExecutionProfile: &profile,
		Path:             filepath.Join(s.T().TempDir(), "execution"),
		SourceCode:       mustGetCompilerTemplateByLanguage("python"),
		Compiler:         mustGetCompilerByLanguage("python"),
		Test: &Test{
			ID:                 uuid.NewString(),
			StdinData:          []string{"first line", "second line"},
			ExpectedStdoutData: []string{"third line", "fourth line"},
		},
	}
}

func (s *SandboxSuite) TestSimpleExecution() {
	s.Run("container should run provided code snippet to completion", func() {
		// remove the test, this is not going to perform this kind of testing
		// but validating tests will be performed in another set of tests.
		s.request.Test = nil

		id, complete, err := s.manager.AddContainer(s.ctx, &s.request)

		s.Require().NoError(err)
		s.Require().NotEmpty(id)

		<-complete

		result := s.manager.GetResponse(s.ctx, id)

		s.Equal(Finished.String(), result.Status.String())
		s.Equal(NoTest.String(), result.TestStatus.String())
		s.Equal("Hello, World!", result.Output[0])

		s.NoError(s.manager.RemoveContainer(s.ctx, id, false))
	})
}

func TestSandboxTestSuite(t *testing.T) {
	suite.Run(t, new(SandboxSuite))
}
