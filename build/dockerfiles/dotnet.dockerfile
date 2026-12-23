FROM golang:1.27.5-trixie AS BUILDER

WORKDIR /app

COPY go.mod ./
COPY go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -o /runner ./cmd/services/cars-runner

FROM mcr.microsoft.com/dotnet/sdk:11.0.101-resolute

COPY --from=BUILDER /runner /runner

RUN dotnet new console --language 'F#' --framework net11.0 --output /template-f && \
    dotnet new console --language 'C#' --framework net11.0 --output /template-c && \
    rm /template-f/Program.fs /template-c/Program.cs
