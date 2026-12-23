package main

import (
	"net"
	"os"
	"path/filepath"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/recovery"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/validator"

	"compile-and-run-sandbox/internal/api/consumer"
	v1 "compile-and-run-sandbox/internal/gen/pb/content/consumer/v1"

	"google.golang.org/grpc"

	"compile-and-run-sandbox/internal/files"
	"compile-and-run-sandbox/internal/parser"
	"compile-and-run-sandbox/internal/sandbox"

	"github.com/rs/zerolog/log"

	"compile-and-run-sandbox/internal/queue"
	"compile-and-run-sandbox/internal/repository"
)

func main() {
	log.Info().Msg("starting cars-api")
	args := parser.ParseDefaultConfigurationArguments()

	sandbox.LoadEmbeddedTemplateFiles()

	queueRunner, err := queue.NewQueue(&queue.Config{
		Nsq: &queue.NsqConfig{
			Topic:            args.NsqTopic,
			Channel:          args.NsqChannel,
			NsqLookupAddress: args.NsqAddress,
			NsqLookupPort:    args.NsqPort,
			MaxInFlight:      args.MaxConcurrentContainers,
			Consumer:         false,
			Producer:         true,
		},
		Sqs: &queue.SqsConfig{
			QueueURL:        args.SqsQueue,
			WaitTimeSeconds: args.WaitTimeSeconds,
			MaxInFlight:     args.MaxConcurrentContainers,
			Consumer:        false,
		},
	})

	if err != nil {
		log.Fatal().Err(err).Msg("failed to create queue")
	}

	repo, respErr := repository.NewRepository(args.DatabaseConn)

	if respErr != nil {
		log.Fatal().Msg("failed to create database connection")
	}

	fileHandler, err := files.NewFilesHandler(&files.Config{
		Local: &files.LocalConfig{LocalRootPath: filepath.Join(os.TempDir(), "executions")},
		S3:    &files.S3Config{BucketName: args.S3BucketName},
	})

	if err != nil {
		log.Fatal().Err(err).Msg("failed to create file handler")
	}

	lis, err := net.Listen("tcp", ":8080")
	if err != nil {
		log.Fatal().Err(err).Msg("failed to listen")
	}

	server := grpc.NewServer(
		grpc.ChainUnaryInterceptor(
			recovery.UnaryServerInterceptor(),
			validator.UnaryServerInterceptor(),
		),
	)

	v1.RegisterConsumerServiceServer(server, &consumer.Server{
		FileHandler: fileHandler,
		Repo:        repo,
		Queue:       queueRunner,
	})

	log.Info().Msg("listening on :8080")
	if listenErr := server.Serve(lis); listenErr != nil {
		log.Fatal().Err(listenErr).Msg("failed to listen")
	}
}
