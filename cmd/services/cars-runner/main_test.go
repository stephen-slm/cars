package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"compile-and-run-sandbox/internal/memory"
	"compile-and-run-sandbox/internal/sandbox"
)

func TestCompileStopsAfterFirstFailedStep(t *testing.T) {
	fail, err := exec.LookPath("false")
	if err != nil {
		t.Skip("false executable is required")
	}
	touch, err := exec.LookPath("touch")
	if err != nil {
		t.Skip("touch executable is required")
	}
	marker := filepath.Join(t.TempDir(), "second-step")
	_, _, err = compileProject(t.Context(), &sandbox.ExecutionParameters{
		CompileTimeout: 5 * time.Second,
		CompileSteps:   []string{fail, touch + " " + marker},
	})
	require.ErrorAs(t, err, new(*exec.ExitError))
	_, err = os.Stat(marker)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestRunReportsNonzeroExit(t *testing.T) {
	fail, err := exec.LookPath("false")
	if err != nil {
		t.Skip("false executable is required")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stdin"), nil, 0o600))
	_, err = runProject(t.Context(), &sandbox.ExecutionParameters{
		Run:             fail,
		RunTimeout:      5 * time.Second,
		StandardInput:   "stdin",
		ExecutionMemory: 128 * memory.Gigabyte,
	}, dir)
	require.ErrorAs(t, err, new(*exec.ExitError))
}
