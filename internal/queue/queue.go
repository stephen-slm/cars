package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"compile-and-run-sandbox/internal/files"
	"compile-and-run-sandbox/internal/repository"
	"compile-and-run-sandbox/internal/sandbox"
)

type CompileMessage struct {
	ID                 string   `json:"id"`
	Language           string   `json:"language"`
	StdinData          []string `json:"stdin_data"`
	ExpectedStdoutData []string `json:"expected_stdout_data"`
}

type NsqConfig struct {
	Topic            string
	Channel          string
	NsqLookupAddress string
	NsqLookupPort    int
	MaxInFlight      int

	Consumer bool
	Producer bool

	Manager *sandbox.ContainerManager

	Repo repository.Repository

	FilesHandler files.Files
}

type SqsConfig struct {
	// QueueURL is the URL to the SQS queue used to write and read pending executions.
	// If not defined local mode is assumed and NSQ will be attempted instead.
	QueueURL        string
	WaitTimeSeconds int
	MaxInFlight     int

	Consumer bool

	Manager *sandbox.ContainerManager

	Repo repository.Repository

	FilesHandler files.Files
}

type Config struct {
	// The configuration for the NSQ queue which is used in local mode. This will only
	// be used if SqsQueue is not defined or local mode is enforced.
	Nsq *NsqConfig

	// The configuration for the SQS queue. This will only be used if SqsQueue
	// is not defined or local mode is enforced.
	Sqs *SqsConfig

	// If local mode should be forced or not regardless if the SqsQueue is configured.
	ForceLocalMode bool
}

type Queue interface {
	HandleIncomingRequest(data []byte) error
	SubmitMessageToQueue(data []byte) error
	Stop()
}

func NewQueue(config *Config) (Queue, error) {
	if config.ForceLocalMode || config.Sqs == nil || config.Sqs.QueueURL == "" {
		return newNsqQueue(config.Nsq)
	}

	return newSqsQueue(config.Sqs)
}

func handleNewCompileRequest(data []byte, manager *sandbox.ContainerManager, repo repository.Repository, fileHandler files.Files) error {
	var compileMsg CompileMessage

	if err := json.Unmarshal(data, &compileMsg); err != nil {
		return fmt.Errorf("failed to parse compile request: %w", err)
	}

	log.Info().
		Str("id", compileMsg.ID).
		Str("language", compileMsg.Language).
		Msg("handling new compile request")

	compiler, ok := sandbox.Compilers[compileMsg.Language]
	if !ok {
		return fmt.Errorf("unknown compile language %q", compileMsg.Language)
	}

	sourceCode, err := fileHandler.GetFile(compileMsg.ID, compiler.SourceFile)
	if err != nil {
		return fmt.Errorf("failed to load source code: %w", err)
	}

	profile := manager.Profile()
	sandboxRequest := sandbox.Request{
		ID:               compileMsg.ID,
		ExecutionProfile: &profile,
		Path:             filepath.Join(os.TempDir(), "executions", "raw", compileMsg.ID),
		SourceCode:       string(sourceCode),
		Compiler:         compiler,
		Test:             nil,
	}

	if len(compileMsg.StdinData) > 0 || len(compileMsg.ExpectedStdoutData) > 0 {
		sandboxRequest.Test = &sandbox.Test{
			ID:                 compileMsg.ID,
			StdinData:          compileMsg.StdinData,
			ExpectedStdoutData: compileMsg.ExpectedStdoutData,
		}
	}

	if err := repo.UpdateExecutionStatus(compileMsg.ID, sandbox.Created.String()); err != nil {
		return fmt.Errorf("failed to mark execution created: %w", err)
	}

	startCtx, cancelStart := context.WithTimeout(context.Background(), 10*time.Second)
	containerID, complete, err := manager.AddContainer(startCtx, &sandboxRequest)
	cancelStart()
	if err != nil {
		return fmt.Errorf("failed to start container: %w", err)
	}

	finished := false
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := manager.RemoveContainer(ctx, containerID, !finished); err != nil {
			log.Error().Err(err).Str("id", containerID).Msg("failed to remove execution container")
		}
	}()

	if err := repo.UpdateExecutionStatus(compileMsg.ID, sandbox.Running.String()); err != nil {
		return fmt.Errorf("failed to mark execution running: %w", err)
	}

	// Allow for the runner's independent compile and code deadlines plus container
	// startup and exit overhead.
	maxTimeout := sandboxRequest.ExecutionProfile.CodeTimeout +
		sandboxRequest.ExecutionProfile.CompileTimeout + 5*time.Second

	select {
	case <-complete:
		finished = true
	case <-time.After(maxTimeout):
		log.Error().Str("id", containerID).Dur("duration", maxTimeout).Msg("container execution timed out")
		return repo.UpdateExecutionStatus(compileMsg.ID, sandbox.NonDeterministicError.String())
	}

	resp := manager.GetResponse(context.Background(), containerID)

	uploadFiles := []*files.File{{
		ID:   sandboxRequest.ID,
		Name: compiler.OutputFile,
		Data: []byte(strings.Join(resp.Output, "\n")),
	}, {
		ID:   sandboxRequest.ID,
		Name: compiler.OutputErrFile,
		Data: []byte(strings.Join(resp.OutputError, "\n")),
	}}

	if !sandboxRequest.Compiler.Interpreter {
		uploadFiles = append(uploadFiles, &files.File{
			ID:   sandboxRequest.ID,
			Name: compiler.CompilerOutputFile,
			Data: []byte(strings.Join(resp.CompilerOutput, "\n")),
		})
	}

	if err := errors.Join(fileHandler.WriteFiles(uploadFiles...)...); err != nil {
		return fmt.Errorf("failed to store execution output: %w", err)
	}

	updated, err := repo.UpdateExecution(compileMsg.ID, &repository.Execution{
		Status:          resp.Status.String(),
		TestStatus:      resp.TestStatus.String(),
		CompileMs:       resp.CompileTime.Milliseconds(),
		RuntimeMs:       resp.Runtime.Milliseconds(),
		RuntimeMemoryMb: resp.RuntimeMemory.Megabytes(),
	})
	if err != nil {
		return fmt.Errorf("failed to save execution result: %w", err)
	}
	if !updated {
		return errors.New("execution disappeared before result could be saved")
	}

	return nil
}
