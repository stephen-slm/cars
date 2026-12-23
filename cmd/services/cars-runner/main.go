package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"text/template"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"compile-and-run-sandbox/internal/memory"
	"compile-and-run-sandbox/internal/pid"
	"compile-and-run-sandbox/internal/sandbox"
)

func determineExecutionError(err error) sandbox.ContainerStatus {
	if errors.Is(err, memory.LimitExceeded) {
		return sandbox.MemoryConstraintExceeded
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return sandbox.TimeLimitExceeded
	}

	return sandbox.RunTimeError
}

func parseTemplateString(value string, params *sandbox.ExecutionParameters) (string, error) {
	tmpl, err := template.New(params.ID).Parse(value)

	if err != nil {
		return "", err
	}

	result := bytes.Buffer{}
	err = tmpl.Execute(&result, params)

	return result.String(), err
}

func compileProject(ctx context.Context, params *sandbox.ExecutionParameters) (compilerOutput []string, compileTimeNano int64, err error) {
	log.Info().Str("id", params.ID).Msg("compile start")

	// this has to be defined here since we always want this total time
	// and the total time is determined in to defer func.
	var timeAtExecution time.Time
	compileTimeNano = 0

	hasSteps := len(params.CompileSteps) > 0

	if !hasSteps {
		return
	}

	defer func() {
		compileTimeNano = time.Since(timeAtExecution).Nanoseconds()

		log.Info().
			Str("id", params.ID).
			Int64("compile-duration-nano", compileTimeNano).
			Msg("completed compile project")
	}()

	ctx, cancel := context.WithTimeout(ctx, params.CompileTimeout)
	defer cancel()

	timeAtExecution = time.Now()

	for _, step := range params.CompileSteps {
		commandString, parseErr := parseTemplateString(step, params)
		if parseErr != nil {
			err = parseErr
			return
		}

		command := strings.Split(commandString, " ")
		cmd := exec.CommandContext(ctx, command[0], command[1:]...)

		// This time we can simply use Output() to get the result.
		output, cmdErr := cmd.CombinedOutput()

		if len(output) != 0 {
			compilerOutput = strings.Split(string(output), "\n")
		}

		// We want to check the context error to see if the timeout was executed.
		// The error returned by cmd.Output() will be OS specific based on what
		// happens when a process is killed.
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = ctx.Err()
			return
		}

		if cmdErr != nil {
			err = cmdErr
			return
		}
	}

	return
}

type RunExecution struct {
	standardOutput    []string
	errorOutput       []string
	runtimeNano       int64
	memoryConsumption memory.Memory
}

func runProject(ctx context.Context, params *sandbox.ExecutionParameters, dir string) (*RunExecution, error) {
	log.Info().Str("id", params.ID).Msg("run start")

	// this has to be defined here since we always want this total time
	// and the total time is determined in to defer func.
	var timeAtExecution time.Time
	resp := RunExecution{
		memoryConsumption: memory.Byte,
	}

	defer func() {
		if !timeAtExecution.IsZero() {
			resp.runtimeNano = time.Since(timeAtExecution).Nanoseconds()
		}

		log.Info().Str("id", params.ID).
			Int64("runtime-duration-nano", resp.runtimeNano).
			Msg("run complete")
	}()

	ctx, cancel := context.WithTimeout(ctx, params.RunTimeout)
	defer cancel()

	// Create the command with our context
	parsedCommand, err := parseTemplateString(params.Run, params)
	if err != nil {
		return &resp, err
	}

	command := strings.Split(parsedCommand, " ")

	inputFile, err := os.Open(filepath.Join(dir, params.StandardInput))
	if err != nil {
		return &resp, err
	}
	defer func() { _ = inputFile.Close() }()

	outputFile, err := os.OpenFile(filepath.Join(dir, "run-standard-output"), os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return &resp, err
	}
	defer func() { _ = outputFile.Close() }()
	outputErrFile, err := os.OpenFile(filepath.Join(dir, "run-error-output"), os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return &resp, err
	}
	defer func() { _ = outputErrFile.Close() }()

	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = dir
	cmd.Stdin = inputFile
	cmd.Stdout = outputFile
	cmd.Stderr = outputErrFile

	// execution channel used to determine when to stop reading memory
	// information from the PID. Channel will be closed once the wait has
	// completed fully.
	pidDone := make(chan any)
	timeAtExecution = time.Now()

	cmdErr := cmd.Start()
	if cmdErr != nil {
		return &resp, cmdErr
	}

	var waitErr error
	go func() {
		defer close(pidDone)
		waitErr = cmd.Wait()
	}()

	pidStats := pid.StreamPid(pidDone, cmd.Process.Pid)

	sampleLogger := log.Sample(&zerolog.BurstSampler{
		Burst:       5,
		Period:      time.Millisecond * 25,
		NextSampler: &zerolog.BasicSampler{N: 10},
	})

	for state := range pidStats {
		if state.Memory > resp.memoryConsumption {
			resp.memoryConsumption = state.Memory

			sampleLogger.Debug().
				Int("pid", cmd.Process.Pid).
				Float64("memory-mb", resp.memoryConsumption.Megabytes()).
				Float64("max-memory-mb", params.ExecutionMemory.Megabytes()).
				Msg("state-metrics")

			if resp.memoryConsumption > params.ExecutionMemory {
				log.Info().
					Int("pid", cmd.Process.Pid).
					Float64("memory-mb", resp.memoryConsumption.Megabytes()).
					Float64("max-memory-mb", params.ExecutionMemory.Megabytes()).
					Msg("state-metrics")

				_ = cmd.Process.Kill()
				<-pidDone
				return &resp, memory.LimitExceeded
			}
		}
	}

	<-pidDone
	finalProcessMaxMemory := memory.Byte
	if systemUsage, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
		finalProcessMaxMemory = memory.Memory(systemUsage.Maxrss * 1024)
	}

	log.Info().
		Int("pid", cmd.Process.Pid).
		Float64("pid-max-memory-mb", resp.memoryConsumption.Megabytes()).
		Float64("container-max-memory-mb", params.ExecutionMemory.Megabytes()).
		Float64("process-state-max-memory-mb", finalProcessMaxMemory.Megabytes()).
		Msg("state-metrics")

	if finalProcessMaxMemory > resp.memoryConsumption {
		resp.memoryConsumption = finalProcessMaxMemory
	}

	// last check for being over the memory limit, this can catch anything that
	// happened after the final recording but the cmd process managed to get
	// determine a higher value.
	if resp.memoryConsumption > params.ExecutionMemory {
		return &resp, memory.LimitExceeded
	}

	if _, err := outputFile.Seek(0, 0); err != nil {
		return &resp, err
	}
	if _, err := outputErrFile.Seek(0, 0); err != nil {
		return &resp, err
	}

	// only take the first 1k from both the error output and the standard output
	// this is by design to stop the chance of people abusing the system and
	// writing infinitely to the output streams until it crashes the memory
	// on read.
	scanner := bufio.NewScanner(outputFile)
	scanner.Split(bufio.ScanLines)

	outputLines := make([]string, 0)
	var outputLinesCount int

	for scanner.Scan() {
		outputLines = append(outputLines, scanner.Text())
		outputLinesCount++

		if outputLinesCount >= 1_000 {
			break
		}
	}

	outputErrLines := make([]string, 0)
	var outputErrLinesCount int

	scanner = bufio.NewScanner(outputErrFile)
	scanner.Split(bufio.ScanLines)

	for scanner.Scan() {
		outputErrLines = append(outputErrLines, scanner.Text())
		outputErrLinesCount++

		if outputErrLinesCount >= 1_000 {
			break
		}
	}

	resp.standardOutput = outputLines
	resp.errorOutput = outputErrLines

	// We want to check the context error to see if the timeout was executed.
	// The error returned by cmd.Output() will be OS specific based on what
	// happens when a process is killed.
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &resp, ctx.Err()
	}

	return &resp, waitErr
}

func main() {
	fileBytes, runnerFileErr := os.ReadFile("/input/runner.json")

	if runnerFileErr != nil {
		log.Fatal().Err(runnerFileErr).Msg("runner.json failed to be read")
	}

	var params sandbox.ExecutionParameters
	if err := json.Unmarshal(fileBytes, &params); err != nil {
		log.Fatal().Err(err).Msg("invalid runner.json configuration")
	}

	log.Info().Str("id", params.ID).Msg("executing incoming request")

	responseCode := sandbox.Finished

	ctx := context.Background()

	var runExecution = &RunExecution{}
	var compilerOutput []string
	var compileTime int64
	var compileErr, runtimeErr error

	// configure the file for th compiled output, this is the text
	// outputted when the compiler is running.
	compilerOutput, compileTime, compileErr = compileProject(ctx, &params)

	if compileErr != nil {
		log.Error().Err(compileErr).Msg("error occurred when executing compile")
		responseCode = sandbox.CompilationFailed
		if errors.Is(compileErr, context.DeadlineExceeded) {
			responseCode = sandbox.TimeLimitExceeded
		}
	}

	// output file for the actual execution
	if responseCode == sandbox.Finished {
		runExecution, runtimeErr = runProject(ctx, &params, "/input")

		if runtimeErr != nil {
			log.Error().Err(runtimeErr).Msg("error occurred when running code")
			responseCode = determineExecutionError(runtimeErr)
		}
	}

	executionResponse := sandbox.ExecutionResponse{
		CompileTime:        compileTime,
		CompilerOutput:     compilerOutput,
		Output:             runExecution.standardOutput,
		OutputErr:          runExecution.errorOutput,
		Runtime:            runExecution.runtimeNano,
		RuntimeMemoryBytes: runExecution.memoryConsumption.Bytes(),
		Status:             responseCode,
	}

	resp, err := json.Marshal(executionResponse)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to encode execution response")
	}
	if err := os.WriteFile("/input/runner-out.json", resp, 0o644); err != nil {
		log.Fatal().Err(err).Msg("failed to write execution response")
	}
}
