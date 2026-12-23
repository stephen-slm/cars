FROM golang:1.27.5-trixie AS BUILDER

WORKDIR /app

COPY go.mod ./
COPY go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -o /runner ./cmd/services/cars-runner

FROM golang:1.27.5-trixie

COPY --from=BUILDER /runner /runner

RUN mkdir /project && cd /project && go mod init project
