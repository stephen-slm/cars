package parser

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

type Arguments struct {
	DatabaseConn            string
	MaxConcurrentContainers int
	WaitTimeSeconds         int
	SqsQueue                string
	S3BucketName            string

	NsqAddress string
	NsqChannel string
	NsqPort    int
	NsqTopic   string
}

func ParseDefaultConfigurationArguments() Arguments {
	args, err := parseArguments(flag.CommandLine, os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	return args
}

func parseArguments(flags *flag.FlagSet, argv []string) (Arguments, error) {
	var args Arguments
	flags.StringVar(&args.DatabaseConn, "database-connection-string", "host=127.0.0.1 user=root password=root port=54320 dbname=compile TimeZone=UTC", "PostgreSQL connection string")
	flags.IntVar(&args.MaxConcurrentContainers, "max-concurrent-containers", 5, "maximum simultaneous executions")
	flags.IntVar(&args.WaitTimeSeconds, "wait-time-seconds", 10, "SQS long poll duration in seconds")
	flags.StringVar(&args.SqsQueue, "sqs-queue", "", "SQS queue URL")
	flags.StringVar(&args.S3BucketName, "s3-bucket", "", "S3 bucket for source and output files")

	flags.StringVar(&args.NsqAddress, "nsq-address", "127.0.0.1", "nsqd host")
	flags.StringVar(&args.NsqChannel, "nsq-channel", "main", "NSQ channel")
	flags.IntVar(&args.NsqPort, "nsq-port", 4150, "nsqd TCP port")
	flags.StringVar(&args.NsqTopic, "nsq-topic", "containers", "NSQ topic")

	if err := flags.Parse(argv); err != nil {
		return Arguments{}, err
	}

	set := make(map[string]bool)
	flags.Visit(func(f *flag.Flag) { set[f.Name] = true })
	var envErr error
	flags.VisitAll(func(f *flag.Flag) {
		if set[f.Name] || envErr != nil {
			return
		}
		name := strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))
		if value, ok := os.LookupEnv(name); ok && value != "" {
			envErr = flags.Set(f.Name, value)
		}
	})
	if envErr != nil {
		return Arguments{}, envErr
	}
	if args.MaxConcurrentContainers < 1 {
		return Arguments{}, fmt.Errorf("max-concurrent-containers must be positive")
	}
	return args, nil
}
