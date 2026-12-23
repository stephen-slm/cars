package queue

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/rs/zerolog/log"
)

type sqsClient interface {
	ReceiveMessage(context.Context, *sqs.ReceiveMessageInput, ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error)
	SendMessage(context.Context, *sqs.SendMessageInput, ...func(*sqs.Options)) (*sqs.SendMessageOutput, error)
	DeleteMessage(context.Context, *sqs.DeleteMessageInput, ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error)
}

type SqsQueue struct {
	config   *SqsConfig
	sqsQueue sqsClient
	cancel   context.CancelFunc
	done     <-chan struct{}
}

func newSqsQueue(sqsConfig *SqsConfig) (SqsQueue, error) {
	if sqsConfig.Consumer {
		if sqsConfig.MaxInFlight < 0 {
			return SqsQueue{}, fmt.Errorf("SQS max in flight must be nonnegative: %d", sqsConfig.MaxInFlight)
		}
		if sqsConfig.WaitTimeSeconds < 0 || sqsConfig.WaitTimeSeconds > 20 {
			return SqsQueue{}, fmt.Errorf("SQS wait time must be between 0 and 20 seconds: %d", sqsConfig.WaitTimeSeconds)
		}
	}

	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		return SqsQueue{}, fmt.Errorf("load AWS configuration for SQS: %w", err)
	}

	queue := SqsQueue{config: sqsConfig, sqsQueue: sqs.NewFromConfig(cfg)}
	if sqsConfig.Consumer {
		queue.startConsumer(queue.HandleIncomingRequest)
	}

	return queue, nil
}

func (s *SqsQueue) startConsumer(handle func([]byte) error) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.cancel = cancel
	s.done = done

	go func() {
		defer close(done)
		s.pollMessages(ctx, handle)
	}()
}

func (s SqsQueue) pollMessages(ctx context.Context, handle func([]byte) error) {
	input := &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(s.config.QueueURL),
		MaxNumberOfMessages: int32(min(s.config.MaxInFlight, 10)),
		WaitTimeSeconds:     int32(s.config.WaitTimeSeconds),
	}

	for ctx.Err() == nil {
		output, err := s.sqsQueue.ReceiveMessage(ctx, input)
		if err != nil {
			if ctx.Err() != nil {
				return
			}

			log.Err(err).Msg("failed to receive SQS messages")
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
				continue
			}
		}

		var wg sync.WaitGroup
		for i := range output.Messages {
			wg.Go(func() {
				s.handleMessage(&output.Messages[i], handle)
			})
		}
		wg.Wait()
	}
}

func (s SqsQueue) handleMessage(message *types.Message, handle func([]byte) error) {
	if err := handle([]byte(aws.ToString(message.Body))); err != nil {
		log.Err(err).Str("id", aws.ToString(message.MessageId)).Msg("failed to handle incoming compile request")
		return
	}

	// Stop cancels receiving, but messages already handled still need acknowledgement.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if _, err := s.sqsQueue.DeleteMessage(ctx, &sqs.DeleteMessageInput{
		QueueUrl:      aws.String(s.config.QueueURL),
		ReceiptHandle: message.ReceiptHandle,
	}); err != nil {
		log.Err(err).Str("id", aws.ToString(message.MessageId)).Msg("failed to delete SQS message")
	}
}

func (s SqsQueue) HandleIncomingRequest(data []byte) error {
	return handleNewCompileRequest(data, s.config.Manager, s.config.Repo, s.config.FilesHandler)
}

func (s SqsQueue) SubmitMessageToQueue(data []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	_, err := s.sqsQueue.SendMessage(ctx, &sqs.SendMessageInput{
		MessageBody: aws.String(string(data)),
		QueueUrl:    aws.String(s.config.QueueURL),
	})

	return err
}

func (s SqsQueue) Stop() {
	if s.cancel != nil {
		s.cancel()
		<-s.done
	}
}
