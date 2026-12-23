package queue

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

type sqsConsumerStub struct {
	sqsClient
	receive func(context.Context, *sqs.ReceiveMessageInput) (*sqs.ReceiveMessageOutput, error)
	delete  func(context.Context, *sqs.DeleteMessageInput)
}

func (s sqsConsumerStub) ReceiveMessage(ctx context.Context, input *sqs.ReceiveMessageInput, _ ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error) {
	return s.receive(ctx, input)
}

func (s sqsConsumerStub) DeleteMessage(ctx context.Context, input *sqs.DeleteMessageInput, _ ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error) {
	s.delete(ctx, input)
	return &sqs.DeleteMessageOutput{}, nil
}

func TestSQSConsumerRetriesReceiveAndAcknowledgesSuccessfulMessages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		receives := 0
		polling := make(chan struct{})
		deleted := make(chan string, 2)
		client := sqsConsumerStub{
			receive: func(ctx context.Context, input *sqs.ReceiveMessageInput) (*sqs.ReceiveMessageOutput, error) {
				receives++
				switch receives {
				case 1:
					return nil, errors.New("temporary receive failure")
				case 2:
					if input.MaxNumberOfMessages != 10 {
						t.Errorf("receive batch size = %d, want SQS maximum of 10", input.MaxNumberOfMessages)
					}
					return &sqs.ReceiveMessageOutput{Messages: []types.Message{
						{Body: aws.String("success"), ReceiptHandle: aws.String("handled")},
						{Body: aws.String("failure"), ReceiptHandle: aws.String("retry")},
					}}, nil
				default:
					close(polling)
					<-ctx.Done()
					return nil, ctx.Err()
				}
			},
			delete: func(_ context.Context, input *sqs.DeleteMessageInput) {
				deleted <- aws.ToString(input.ReceiptHandle)
			},
		}
		queue := SqsQueue{config: &SqsConfig{MaxInFlight: 15}, sqsQueue: client}
		queue.startConsumer(func(data []byte) error {
			if string(data) == "success" {
				return nil
			}
			return errors.New("handler failed")
		})

		<-polling
		queue.Stop()
		close(deleted)
		if receipt := <-deleted; receipt != "handled" {
			t.Errorf("deleted receipt = %q, want handled", receipt)
		}
		if receipt, ok := <-deleted; ok {
			t.Errorf("unexpected additional acknowledgement for %q", receipt)
		}
	})
}

func TestSQSConsumerStopDrainsInFlightMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan struct{})
		finish := make(chan struct{})
		stopped := make(chan struct{})
		var deleted bool
		client := sqsConsumerStub{
			receive: func(ctx context.Context, _ *sqs.ReceiveMessageInput) (*sqs.ReceiveMessageOutput, error) {
				select {
				case <-started:
					t.Error("consumer polled again during shutdown")
					<-ctx.Done()
					return nil, ctx.Err()
				default:
					return &sqs.ReceiveMessageOutput{Messages: []types.Message{
						{Body: aws.String("success"), ReceiptHandle: aws.String("handled")},
					}}, nil
				}
			},
			delete: func(ctx context.Context, _ *sqs.DeleteMessageInput) {
				if ctx.Err() != nil {
					t.Errorf("shutdown canceled acknowledgement: %v", ctx.Err())
				}
				deleted = true
			},
		}
		queue := SqsQueue{config: &SqsConfig{}, sqsQueue: client}
		queue.startConsumer(func([]byte) error {
			close(started)
			<-finish
			return nil
		})

		<-started
		go func() {
			queue.Stop()
			close(stopped)
		}()
		synctest.Wait()
		select {
		case <-stopped:
			t.Error("Stop returned before the running handler completed")
		default:
		}
		close(finish)
		<-stopped
		if !deleted {
			t.Error("Stop returned without acknowledging the handled message")
		}
	})
}
