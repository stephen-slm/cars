FROM golang:1.27.5-trixie AS BUILDER

WORKDIR /app

COPY go.mod ./
COPY go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -o /runner ./cmd/services/cars-runner

FROM pypy:3.11-8.0.1-trixie

COPY --from=BUILDER /runner /runner

RUN apt-get  update
RUN apt-get install coreutils
