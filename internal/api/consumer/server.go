package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"gorm.io/gorm"

	"compile-and-run-sandbox/internal/files"
	consumerv1 "compile-and-run-sandbox/internal/gen/pb/content/consumer/v1"
	"compile-and-run-sandbox/internal/queue"
	"compile-and-run-sandbox/internal/repository"
	"compile-and-run-sandbox/internal/sandbox"
)

type Server struct {
	consumerv1.UnimplementedConsumerServiceServer

	FileHandler files.Files
	Repo        repository.Repository
	Queue       queue.Queue
}

func (s Server) GetCompileResult(_ context.Context, in *consumerv1.GetCompileResultRequest) (*consumerv1.GetCompileResultResponse, error) {
	parsedIDValue, err := uuid.Parse(in.GetId())

	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid execution ID")
	}

	execution, err := s.Repo.GetExecution(parsedIDValue.String())

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, status.Error(codes.NotFound, "execution does not exist")
	}
	if err != nil {
		log.Error().Err(err).Msg("failed to load execution")
		return nil, status.Error(codes.Internal, "failed to load execution")
	}

	resp := &consumerv1.GetCompileResultResponse{
		Status:          execution.Status,
		TestStatus:      execution.TestStatus,
		CompileMs:       execution.CompileMs,
		Language:        execution.Language,
		RuntimeMs:       execution.RuntimeMs,
		RuntimeMemoryMb: execution.RuntimeMemoryMb,
		Output:          "",
		OutputError:     "",
	}

	compiler, ok := sandbox.Compilers[execution.Language]
	if !ok {
		return nil, status.Error(codes.Internal, "execution has an unknown language")
	}

	if data, outputErr := s.FileHandler.GetFile(parsedIDValue.String(), compiler.OutputFile); outputErr == nil {
		resp.Output = string(data)
	}

	if data, outputErr := s.FileHandler.GetFile(parsedIDValue.String(), compiler.OutputErrFile); outputErr == nil {
		resp.OutputError = string(data)
	}

	if data, outputErr := s.FileHandler.GetFile(parsedIDValue.String(), compiler.CompilerOutputFile); outputErr == nil {
		resp.CompilerOutput = string(data)
	}

	return resp, nil
}

func (s Server) CreateCompile(_ context.Context, req *consumerv1.CreateCompileRequest) (*consumerv1.CreateCompileResponse, error) {
	language := req.GetLanguage()
	compiler, ok := sandbox.Compilers[language]
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "unknown language")
	}

	requestID := uuid.NewString()
	if err := s.FileHandler.WriteFile(&files.File{
		ID:   requestID,
		Name: compiler.SourceFile,
		Data: []byte(req.GetSource()),
	}); err != nil {
		log.Error().Err(err).Msg("failed to store source")
		return nil, status.Error(codes.Internal, "failed to store source")
	}

	data, err := json.Marshal(queue.CompileMessage{
		ID:                 requestID,
		Language:           language,
		StdinData:          req.GetStandardInData(),
		ExpectedStdoutData: req.GetExpectedStandardOutData(),
	})
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to encode compile request")
	}

	if err := s.Repo.InsertExecution(&repository.Execution{
		ID:         requestID,
		Language:   language,
		Status:     sandbox.NotRan.String(),
		TestStatus: sandbox.TestNotRan.String(),
	}); err != nil {
		log.Error().Err(err).Msg("failed to create execution record")
		return nil, status.Error(codes.Internal, "failed to create execution record")
	}

	if err := s.Queue.SubmitMessageToQueue(data); err != nil {
		log.Error().Err(err).Msg("failed to enqueue compile request")
		return nil, status.Error(codes.Unavailable, "failed to enqueue compile request")
	}

	return &consumerv1.CreateCompileResponse{
		Id: requestID,
	}, nil
}

func (s Server) GetSupportedLanguages(_ context.Context, _ *emptypb.Empty) (*consumerv1.GetSupportedLanguagesResponse, error) {
	supported := make([]*consumerv1.SupportedLanguage, 0, len(sandbox.Compilers))

	for langCode, compiler := range sandbox.Compilers {
		supportedLang := &consumerv1.SupportedLanguage{
			LanguageCode: langCode,
			DisplayName:  compiler.Language,
		}

		if compiler.Compiler != "" && !strings.EqualFold(compiler.Compiler, langCode) {
			supportedLang.DisplayName = fmt.Sprintf("%s (%s)", compiler.Language, compiler.Compiler)
		}

		supported = append(supported, supportedLang)
	}

	sort.Slice(supported, func(i, j int) bool {
		return supported[i].DisplayName < supported[j].DisplayName
	})

	return &consumerv1.GetSupportedLanguagesResponse{
		Languages: supported,
	}, nil

}

func (s Server) GetTemplate(_ context.Context, in *consumerv1.GetTemplateRequest) (*consumerv1.GetTemplateResponse, error) {
	if template, ok := sandbox.CompilerTemplate[in.Language]; ok {
		return &consumerv1.GetTemplateResponse{
			Template: template,
		}, nil
	}

	return nil, status.Errorf(codes.NotFound, "template for language %q does not exist", in.GetLanguage())
}

func (s Server) Ping(_ context.Context, _ *emptypb.Empty) (*consumerv1.PingResponse, error) {
	return &consumerv1.PingResponse{Message: "ping"}, nil
}
