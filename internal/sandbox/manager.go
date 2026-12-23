package sandbox

import (
	"context"
	"sync"

	"github.com/moby/moby/client"

	"compile-and-run-sandbox/internal/config"
	"compile-and-run-sandbox/internal/docker"
)

type ContainerManager struct {
	containers   sync.Map
	dockerClient *client.Client
	profile      Profile
	lifetime     context.Context
	cancel       context.CancelFunc

	// A slot is held from startup until the consumer removes the container.
	limiter chan struct{}
}

func NewSandboxContainerManager(ctx context.Context, dockerClient *client.Client, maxConcurrentContainers int) (*ContainerManager, error) {
	info, err := docker.DaemonInfo(ctx, dockerClient)
	if err != nil {
		return nil, err
	}
	profile, err := profileForDaemon(config.GetCurrentEnvironment(), info)
	if err != nil {
		return nil, err
	}

	lifetime, cancel := context.WithCancel(context.Background())
	return &ContainerManager{
		limiter:      make(chan struct{}, maxConcurrentContainers),
		dockerClient: dockerClient,
		profile:      profile,
		lifetime:     lifetime,
		cancel:       cancel,
	}, nil
}

// Profile returns a copy of the execution profile resolved for the daemon.
func (s *ContainerManager) Profile() Profile {
	return s.profile
}

func (s *ContainerManager) AddContainer(ctx context.Context, request *Request) (containerID string, complete <-chan string, err error) {
	select {
	case <-ctx.Done():
		return "", nil, ctx.Err()
	case <-s.lifetime.Done():
		return "", nil, s.lifetime.Err()
	case s.limiter <- struct{}{}:
	}
	if err := s.lifetime.Err(); err != nil {
		<-s.limiter
		return "", nil, err
	}

	startupCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(s.lifetime, cancel)
	defer stop()

	container := &Container{client: s.dockerClient, request: request}
	containerID, complete, err = container.run(startupCtx, s.lifetime)
	if err != nil {
		<-s.limiter
		return containerID, complete, err
	}

	s.containers.Store(containerID, container)
	return containerID, complete, nil
}

func (s *ContainerManager) RemoveContainer(ctx context.Context, containerID string, kill bool) error {
	ref, ok := s.containers.LoadAndDelete(containerID)
	if !ok {
		return nil
	}
	defer func() { <-s.limiter }()

	container := ref.(*Container)
	if kill {
		err := container.remove(ctx, true)
		container.cancelWait()
		<-container.complete
		return err
	}
	if !container.request.ExecutionProfile.AutoRemove {
		return container.remove(ctx, false)
	}
	return nil
}

func (s *ContainerManager) GetResponse(_ context.Context, containerID string) *Response {
	if container := s.getContainer(containerID); container != nil {
		return container.GetResponse()
	}

	return nil
}

func (s *ContainerManager) getContainer(id string) *Container {
	ref, ok := s.containers.Load(id)
	if !ok {
		return nil
	}
	return ref.(*Container)
}

// Stop cancels the remaining container waits after the queue has drained.
func (s *ContainerManager) Stop() {
	s.cancel()
	s.containers.Range(func(_, ref any) bool {
		<-ref.(*Container).complete
		return true
	})
}
