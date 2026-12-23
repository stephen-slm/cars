package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/moby/moby/client"
	"github.com/rs/zerolog/log"

	"compile-and-run-sandbox/internal/files"
	"compile-and-run-sandbox/internal/parser"
	"compile-and-run-sandbox/internal/queue"
	"compile-and-run-sandbox/internal/repository"
	"compile-and-run-sandbox/internal/sandbox"
)

func main() {
	log.Info().Msg("starting cars-loader")
	args := parser.ParseDefaultConfigurationArguments()

	log.Info().Msg("starting docker client")
	dockerClient, dockerErr := client.New(client.FromEnv)

	if dockerErr != nil {
		log.Fatal().Err(dockerErr).Msg("failed to configure Docker client")
	}
	defer func() {
		if err := dockerClient.Close(); err != nil {
			log.Error().Err(err).Msg("failed to close Docker client")
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	manager, err := sandbox.NewSandboxContainerManager(ctx, dockerClient, args.MaxConcurrentContainers)
	cancel()
	if err != nil {
		log.Fatal().Err(err).Msg("failed to initialize sandbox manager")
	}
	runtime := manager.Profile().Runtime.String()
	if runtime == "" {
		runtime = "default"
	}
	log.Info().Str("runtime", runtime).Str("apiVersion", dockerClient.ClientVersion()).Msg("initialized sandbox manager")

	repo, err := repository.NewRepository(args.DatabaseConn)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to create repository")
	}

	fileHandler, err := files.NewFilesHandler(&files.Config{
		Local: &files.LocalConfig{LocalRootPath: filepath.Join(os.TempDir(), "executions")},
		S3:    &files.S3Config{BucketName: args.S3BucketName},
	})

	if err != nil {
		log.Fatal().Err(err).Msg("failed to create file handler")
	}

	log.Info().Msg("starting Queue")
	queueRunner, err := queue.NewQueue(&queue.Config{
		Nsq: &queue.NsqConfig{
			Topic:            args.NsqTopic,
			Channel:          args.NsqChannel,
			NsqLookupAddress: args.NsqAddress,
			NsqLookupPort:    args.NsqPort,
			MaxInFlight:      args.MaxConcurrentContainers,
			Consumer:         true,
			Producer:         false,
			Manager:          manager,
			Repo:             repo,
			FilesHandler:     fileHandler,
		},
		Sqs: &queue.SqsConfig{
			QueueURL:        args.SqsQueue,
			WaitTimeSeconds: args.WaitTimeSeconds,
			MaxInFlight:     args.MaxConcurrentContainers,
			Consumer:        true,
			Manager:         manager,
			Repo:            repo,
			FilesHandler:    fileHandler,
		},
	})

	if err != nil {
		log.Fatal().Err(err).Msg("failed to create queue")
	}

	// wait for signal to exit
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	<-sigChan

	queueRunner.Stop()
	manager.Stop()
}
