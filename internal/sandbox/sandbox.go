//go:generate stringer -type=ContainerStatus
//go:generate stringer -type=ContainerTestStatus

package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"

	"compile-and-run-sandbox/internal/memory"
	"compile-and-run-sandbox/internal/sandbox/unix"
)

type ContainerTestStatus int
type ContainerStatus int

const (
	NoTest ContainerTestStatus = iota
	TestNotRan
	TestFailed
	TestPassed
)

const (
	// NotRan - The test case has not yet executed. This is the default case for the test. And
	// should only be updated if and when the test has run and exceeded or ran and failed.
	NotRan ContainerStatus = iota

	Created
	Running
	Killing
	Killed
	Finished

	MemoryConstraintExceeded
	TimeLimitExceeded
	ProvidedTestFailed
	CompilationFailed
	RunTimeError
	NonDeterministicError
)

type Test struct {
	// The internal id of the test, this will be used to ensure that when the response comes
	// through that there is a related id to match it up with th request.
	ID string
	// The standard input data that will be used with the given code file. This can be used for when
	// projects require that a given code input should  be executing after reading input. e.g. taking
	// in a input and performing actions on it.
	StdinData []string
	// The expected standard output for the test case. After execution of the standard input, and
	// the data has been returned. This is what we are going to ensure the given test case matches
	// before providing a result.
	ExpectedStdoutData []string
}

type Request struct {
	// The internal id of the request, this will be used to ensure that when the
	// response comes through that there is a related id to match it up with the
	// request.
	ID string
	// The ExecutionProfile describes the configuration of the container duration
	// execution, including its upper and lower limits. Its max compile and
	// runtime values.
	ExecutionProfile *Profile
	// The given path that would be mounted and shared with the given docker
	// container. This is where the container will be reading the source code
	// from and writing the response too. Once this has been completed, this
	// is the path to files that
	// will be cleaned up.
	Path string
	// The source code that will be executed, this is the code that will be
	// written to the path and mounted to the docker container.
	SourceCode string
	// The reference details of the compilerName that will be running the code.
	// Including details of the language, compilerName name (or interrupter)
	// and the name of the given output file.
	Compiler *LanguageCompiler
	// The related test that will be executed with the sandbox, comparing a
	// given input with a given output. This is an optional part since the
	// process could just be completing the code and not actually testing
	// anything.
	Test *Test
}

type ExecutionParameters struct {
	CompileSteps    []string      `json:"compileSteps"`
	CompileTimeout  time.Duration `json:"compileTimeout"`
	ID              string        `json:"ID"`
	Language        string        `json:"language"`
	Run             string        `json:"run"`
	RunTimeout      time.Duration `json:"runTimeout"`
	StandardInput   string        `json:"standardInput"`
	ExecutionMemory memory.Memory `json:"executionMemory"`
}

type ExecutionResponse struct {
	CompileTime        int64           `json:"compileTime"`
	CompilerOutput     []string        `json:"compilerOutput"`
	Output             []string        `json:"output"`
	OutputErr          []string        `json:"output_error"`
	Runtime            int64           `json:"runTime"`
	RuntimeMemoryBytes int64           `json:"runtimeMemory"`
	Status             ContainerStatus `json:"status"`
}

type Response struct {
	// The raw output that was produced by the sandbox compiler running.
	CompilerOutput []string

	// The raw output written into the stdout for the sandbox. This has a hard
	// limit of a given number of characters.
	Output []string

	// The raw output written into the stderr for the sandbox. This has a hard
	// limit of a given number of characters.
	OutputError []string

	// The given status of the sandbox.
	Status ContainerStatus

	// The complete runtime of the container in milliseconds.
	Runtime time.Duration

	// The total memory used during runtime.
	RuntimeMemory memory.Memory

	// The complete compile time of the container in milliseconds (if not interpreter)
	CompileTime time.Duration

	// The result for the test if it was provided.
	TestStatus ContainerTestStatus
}

type Container struct {
	ID string

	executionResponse ExecutionResponse
	complete          chan string
	cancelWait        context.CancelFunc

	client  *client.Client
	request *Request
}

func (d *Container) run(ctx, lifetime context.Context) (id string, complete <-chan string, err error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}

	d.complete = make(chan string)
	defer func() {
		if err != nil {
			if d.ID != "" {
				d.rollback()
			}
			d.cleanup()
			close(d.complete)
		}
	}()

	if err := d.prepare(ctx); err != nil {
		return "", d.complete, err
	}
	if err := d.create(ctx); err != nil {
		return "", d.complete, err
	}

	// Register the wait before start so an immediately exiting, auto-removed
	// container cannot disappear before we observe its completion.
	condition := container.WaitConditionNextExit
	if d.request.ExecutionProfile.AutoRemove {
		condition = container.WaitConditionRemoved
	}
	waitCtx, cancel := context.WithCancel(lifetime)
	d.cancelWait = cancel
	stopStartupCancellation := context.AfterFunc(ctx, cancel)
	wait := d.client.ContainerWait(waitCtx, d.ID, client.ContainerWaitOptions{Condition: condition})
	stopStartupCancellation()
	select {
	case err := <-wait.Error:
		cancel()
		return "", d.complete, errors.Wrap(err, "failed to register container wait")
	default:
	}

	if _, err := d.client.ContainerStart(ctx, d.ID, client.ContainerStartOptions{}); err != nil {
		cancel()
		// Drain the SDK's terminal response even if start failed.
		_ = waitForContainer(wait)
		return "", d.complete, errors.Wrap(err, "failed to start the container")
	}

	go d.finish(waitCtx, wait)
	return d.ID, d.complete, nil
}

// prepare the sandbox environment for execution, creates the temp file locations, writes down
// / the source code file and ensures that all properties are correct and valid for execution.
// / If all is prepared properly, no error will be returned.
func (d *Container) prepare(_ context.Context) error {
	// Create the temporary directory that will be used for storing the source code, standard
	// input and then the location in which the compilerName will write the standard output and the
	// standard error output. After the data is written and returned, the location will be
	// deleted.
	if err := os.MkdirAll(d.request.Path, 0o750); err != nil {
		return errors.Wrap(err, "failed to make required directories")
	}

	sourceFilePath := filepath.Join(d.request.Path, d.request.Compiler.SourceFile)

	// Go through the process of writing down the source file to disk, this will be used
	// and read again when gathering the results.
	sourceFile, sourceFileErr := os.Create(sourceFilePath)

	if sourceFileErr != nil {
		return errors.Wrap(sourceFileErr, "failed to create source file")
	}

	defer func(sourceFile *os.File) {
		_ = sourceFile.Close()
	}(sourceFile)

	if _, writeErr := sourceFile.WriteString(d.request.SourceCode + "\r\n"); writeErr != nil {
		return errors.Wrap(writeErr, "failed to write source code")
	}

	inputFilePath := filepath.Join(d.request.Path, d.request.Compiler.InputFile)

	// Go through the process of writing down the input file to disk, this will be used
	// and read again when gathering the results.
	inputFile, inputFileErr := os.Create(inputFilePath)

	if inputFileErr != nil {
		return errors.Wrap(inputFileErr, "failed to create input file")
	}

	defer func(inputFile *os.File) {
		_ = inputFile.Close()
	}(inputFile)

	if d.request.Test != nil {
		for _, s := range d.request.Test.StdinData {
			if _, writeErr := fmt.Fprintf(inputFile, "%s\n", s); writeErr != nil {
				return errors.Wrap(writeErr, "failed to write standard in data")
			}
		}
	}

	runnerConfig := filepath.Join(d.request.Path, "runner.json")

	parameters := ExecutionParameters{
		ID:              d.request.ID,
		Language:        d.request.Compiler.Language,
		RunTimeout:      d.request.ExecutionProfile.CodeTimeout,
		CompileTimeout:  d.request.ExecutionProfile.CompileTimeout,
		StandardInput:   d.request.Compiler.InputFile,
		CompileSteps:    d.request.Compiler.compileSteps,
		Run:             d.request.Compiler.runSteps,
		ExecutionMemory: d.request.ExecutionProfile.ExecutionMemory,
	}

	runnerJSONBytes, err := json.Marshal(parameters)
	if err != nil {
		return errors.Wrap(err, "failed to encode runner configuration")
	}
	if writeErr := os.WriteFile(runnerConfig, runnerJSONBytes, 0o644); writeErr != nil {
		return errors.Wrap(writeErr, "failed to write runner configuration")
	}

	return nil

}

func (d *Container) create(ctx context.Context) error {
	workingDirectory := unix.ConvertPathToUnix(d.request.Path)
	profile := d.request.ExecutionProfile
	create, err := d.client.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: d.request.ID,
		Config: &container.Config{
			Entrypoint: []string{"/runner"},
			Image:      d.request.Compiler.VirtualMachineName,
			WorkingDir: "/input",
		},
		HostConfig: &container.HostConfig{
			Runtime:     profile.Runtime.String(),
			AutoRemove:  profile.AutoRemove,
			NetworkMode: network.NetworkNone,
			Binds:       []string{workingDirectory + ":/input"},
			Resources: container.Resources{
				Memory:     profile.ContainerMemory.Bytes(),
				MemorySwap: profile.MemorySwap.Bytes(),
			},
		},
	})
	if err != nil {
		return errors.Wrap(err, "failed to create container")
	}
	d.ID = create.ID
	return nil
}

func (d *Container) remove(ctx context.Context, force bool) error {
	_, err := d.client.ContainerRemove(ctx, d.ID, client.ContainerRemoveOptions{
		Force:         force,
		RemoveVolumes: true,
	})
	if errdefs.IsNotFound(err) {
		return nil
	}
	return errors.Wrap(err, "failed to remove container")
}

func (d *Container) rollback() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := d.remove(ctx, true); err != nil {
		log.Err(err).Str("containerID", d.ID).Msg("failed to clean up container")
	}
}

func (d *Container) cleanup() {
	if err := os.RemoveAll(d.request.Path); err != nil {
		log.Err(err).Str("requestID", d.request.ID).Msg("failed to clean up temp directory")
	}
}

func waitForContainer(wait client.ContainerWaitResult) error {
	select {
	case err := <-wait.Error:
		return err
	case result := <-wait.Result:
		if result.Error != nil {
			return errors.New(result.Error.Message)
		}
		return nil
	}
}

func (d *Container) finish(ctx context.Context, wait client.ContainerWaitResult) {
	defer close(d.complete)
	defer d.cancelWait()

	if err := waitForContainer(wait); err != nil {
		d.executionResponse.Status = NonDeterministicError
		if ctx.Err() == nil {
			log.Err(err).Str("containerID", d.ID).Msg("failed to wait for container")
			d.rollback()
		}
	} else if err := d.readRunnerOutput(); err != nil {
		d.executionResponse = ExecutionResponse{Status: NonDeterministicError}
		log.Err(err).Str("requestID", d.request.ID).Msg("failed to read sandbox result")
	}

	d.cleanup()
}

func (d *Container) readRunnerOutput() error {
	fileBytes, err := os.ReadFile(filepath.Join(d.request.Path, "runner-out.json"))
	if err != nil {
		return err
	}
	return json.Unmarshal(fileBytes, &d.executionResponse)
}

// GetResponse returns the sandbox response after completion.
func (d *Container) GetResponse() *Response {
	select {
	case <-d.complete:
	default:
		return nil
	}

	testStatus := NoTest

	if d.executionResponse.Status == Finished && d.request.Test != nil {
		testStatus = TestPassed

		if len(d.executionResponse.Output) != len(d.request.Test.ExpectedStdoutData) {
			testStatus = TestFailed
		} else {
			for i, expectedData := range d.request.Test.ExpectedStdoutData {
				if d.executionResponse.Output[i] != expectedData {
					testStatus = TestFailed
					break
				}
			}
		}
	}

	return &Response{
		CompilerOutput: d.executionResponse.CompilerOutput,
		Output:         d.executionResponse.Output,
		OutputError:    d.executionResponse.OutputErr,
		Status:         d.executionResponse.Status,
		TestStatus:     testStatus,
		Runtime:        time.Duration(d.executionResponse.Runtime) * time.Nanosecond,
		CompileTime:    time.Duration(d.executionResponse.CompileTime) * time.Nanosecond,
		RuntimeMemory:  memory.Memory(d.executionResponse.RuntimeMemoryBytes),
	}
}
