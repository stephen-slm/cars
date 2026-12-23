package sandbox

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

func TestContainerManagerStartFailureAndFastExit(t *testing.T) {
	root := t.TempDir()
	failedPath := filepath.Join(root, "failed")
	fastPath := filepath.Join(root, "fast")
	fastFinished := make(chan struct{})
	var failedRemoved, fastRemoved atomic.Bool

	mux := http.NewServeMux()
	mux.HandleFunc("HEAD /_ping", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("API-Version", "1.43")
	})
	mux.HandleFunc("GET /v1.43/info", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"OSType":"linux","Runtimes":{"runsc":{}}}`)
	})
	mux.HandleFunc("POST /v1.43/containers/create", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("name") {
		case "failed":
			_, _ = io.WriteString(w, `{"Id":"failed"}`)
		case "fast":
			_, _ = io.WriteString(w, `{"Id":"fast"}`)
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("POST /v1.43/containers/failed/wait", func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	mux.HandleFunc("POST /v1.43/containers/failed/start", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"start failed"}`, http.StatusInternalServerError)
	})
	mux.HandleFunc("DELETE /v1.43/containers/failed", func(w http.ResponseWriter, _ *http.Request) {
		failedRemoved.Store(true)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /v1.43/containers/fast/wait", func(w http.ResponseWriter, r *http.Request) {
		if fastRemoved.Load() {
			http.NotFound(w, r)
			return
		}
		w.(http.Flusher).Flush()
		select {
		case <-fastFinished:
			_, _ = io.WriteString(w, `{"StatusCode":0}`)
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("POST /v1.43/containers/fast/start", func(w http.ResponseWriter, _ *http.Request) {
		output := fmt.Appendf(nil, `{"status":%d,"output":["Hello, World!"]}`, Finished)
		if err := os.WriteFile(filepath.Join(fastPath, "runner-out.json"), output, 0o600); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		fastRemoved.Store(true)
		close(fastFinished)
		w.WriteHeader(http.StatusNoContent)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	dockerClient, err := client.New(client.WithHost("tcp://" + server.Listener.Addr().String()))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, dockerClient.Close()) })

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	manager, err := NewSandboxContainerManager(ctx, dockerClient, 1)
	require.NoError(t, err)
	t.Cleanup(manager.Stop)
	profile := manager.Profile()
	compiler := mustGetCompilerByLanguage("python")

	_, _, err = manager.AddContainer(ctx, &Request{ID: "failed", Path: failedPath, ExecutionProfile: &profile, Compiler: compiler})
	require.ErrorContains(t, err, "failed to start the container")
	require.True(t, failedRemoved.Load(), "the daemon must not retain the failed container")
	require.NoDirExists(t, failedPath)

	startupCtx, cancelStartup := context.WithCancel(ctx)
	defer cancelStartup()
	id, complete, err := manager.AddContainer(startupCtx, &Request{ID: "fast", Path: fastPath, ExecutionProfile: &profile, Compiler: compiler})
	cancelStartup()
	require.NoError(t, err)
	defer func() { require.NoError(t, manager.RemoveContainer(context.Background(), id, false)) }()
	select {
	case <-complete:
	case <-ctx.Done():
		t.Fatal("fast container did not complete")
	}
	result := manager.GetResponse(ctx, id)
	require.NotNil(t, result)
	require.Equal(t, Finished, result.Status)
	require.Equal(t, []string{"Hello, World!"}, result.Output)
	require.NoDirExists(t, fastPath)

	blockedCtx, cancelBlocked := context.WithCancel(ctx)
	defer cancelBlocked()
	blocked := make(chan error, 1)
	go func() {
		_, _, err := manager.AddContainer(blockedCtx, &Request{ID: "blocked"})
		blocked <- err
	}()
	cancelBlocked()
	select {
	case err := <-blocked:
		require.ErrorIs(t, err, context.Canceled)
	case <-ctx.Done():
		t.Fatal("canceled admission remained blocked with a full limiter")
	}
}

func TestProfileRequiresGVisorOutsideDevelopment(t *testing.T) {
	info := system.Info{OSType: "linux"}

	dev, err := profileForDaemon("development", info)
	require.NoError(t, err)
	require.Equal(t, Default, dev.Runtime)

	for _, environment := range []string{"staging", "production"} {
		_, err := profileForDaemon(environment, info)
		require.ErrorContains(t, err, environment+` requires Docker daemon to advertise the "runsc" runtime`)
	}

	info.Runtimes = map[string]system.RuntimeWithStatus{"runsc": {}}
	for _, environment := range []string{"development", "staging", "production"} {
		profile, err := profileForDaemon(environment, info)
		require.NoError(t, err)
		require.Equal(t, GVisor, profile.Runtime)
	}
}
