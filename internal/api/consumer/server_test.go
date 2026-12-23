package consumer

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/validator"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"gorm.io/gorm"

	"compile-and-run-sandbox/internal/files"
	v1 "compile-and-run-sandbox/internal/gen/pb/content/consumer/v1"
	"compile-and-run-sandbox/internal/queue"
	"compile-and-run-sandbox/internal/repository"
)

type executionStore struct {
	repository.Repository
	execution repository.Execution
}

func (s *executionStore) InsertExecution(e *repository.Execution) error {
	s.execution = *e
	return nil
}

func (s *executionStore) GetExecution(id string) (repository.Execution, error) {
	if id != s.execution.ID {
		return repository.Execution{}, gorm.ErrRecordNotFound
	}
	return s.execution, nil
}

type compileQueue struct {
	queue.Queue
	publish func([]byte) error
}

func (q compileQueue) SubmitMessageToQueue(data []byte) error { return q.publish(data) }

func TestCompileRPC(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	storage, err := files.NewFilesHandler(&files.Config{Local: &files.LocalConfig{LocalRootPath: t.TempDir()}})
	require.NoError(t, err)
	store := &executionStore{}
	const source = `print("hello")`
	server := grpc.NewServer(grpc.UnaryInterceptor(validator.UnaryServerInterceptor()))
	v1.RegisterConsumerServiceServer(server, &Server{
		FileHandler: storage,
		Repo:        store,
		Queue: compileQueue{publish: func(data []byte) error {
			var msg queue.CompileMessage
			if err := json.Unmarshal(data, &msg); err != nil {
				return err
			}
			if _, err := store.GetExecution(msg.ID); err != nil {
				return err
			}
			body, err := storage.GetFile(msg.ID, "solution.py")
			if err == nil && string(body) != source {
				return status.Error(codes.DataLoss, "queued source did not match request")
			}
			return err
		}},
	})
	listener := bufconn.Listen(64 << 10)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///cars-test",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	client := v1.NewConsumerServiceClient(conn)

	_, err = client.CreateCompile(ctx, &v1.CreateCompileRequest{Language: "python", Source: "a"})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	accepted, err := client.CreateCompile(ctx, &v1.CreateCompileRequest{Language: "python", Source: source})
	require.NoError(t, err)
	result, err := client.GetCompileResult(ctx, &v1.GetCompileResultRequest{Id: accepted.GetId()})
	require.NoError(t, err)
	require.Equal(t, "python", result.GetLanguage())
	require.Equal(t, "NotRan", result.GetStatus())

	_, err = client.GetCompileResult(ctx, &v1.GetCompileResultRequest{Id: "not-an-id"})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = client.GetCompileResult(ctx, &v1.GetCompileResultRequest{Id: "e9da0a09-1df3-4bfa-9ed1-08a1926136f0"})
	require.Equal(t, codes.NotFound, status.Code(err))
}
