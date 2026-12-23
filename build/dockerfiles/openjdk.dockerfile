FROM golang:1.27.5-trixie AS BUILDER

WORKDIR /app

COPY go.mod ./
COPY go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -o /runner ./cmd/services/cars-runner

FROM eclipse-temurin:27-jdk-resolute

ARG SCALA_VERSION=3.10.1
ARG KOTLIN_VERSION=2.5.0
ARG TARGETARCH

RUN apt-get update && \
    apt-get install -y --no-install-recommends curl unzip && \
    rm -rf /var/lib/apt/lists/* && \
    case "$TARGETARCH" in amd64) scala_arch=x86_64 ;; arm64) scala_arch=aarch64 ;; *) exit 1 ;; esac && \
    curl -fsSLo /tmp/scala.tar.gz "https://github.com/scala/scala3/releases/download/${SCALA_VERSION}/scala3-${SCALA_VERSION}-${scala_arch}-pc-linux.tar.gz" && \
    curl -fsSLo /tmp/kotlin.zip "https://github.com/JetBrains/kotlin/releases/download/v${KOTLIN_VERSION}/kotlin-compiler-${KOTLIN_VERSION}.zip" && \
    mkdir -p /opt/scala && tar -xzf /tmp/scala.tar.gz -C /opt/scala --strip-components=1 && \
    unzip -q /tmp/kotlin.zip -d /opt && \
    mkdir /opt/scala/runtime && \
    ln -s /opt/scala/maven2/org/scala-lang/scala-library/"${SCALA_VERSION}"/*.jar /opt/scala/runtime/ && \
    ln -s /opt/scala/maven2/org/scala-lang/scala3-library_3/"${SCALA_VERSION}"/*.jar /opt/scala/runtime/ && \
    ln -s /opt/scala/bin/scalac /scalac && \
    ln -s /opt/kotlinc/bin/kotlinc /kotlinc && \
    rm /tmp/scala.tar.gz /tmp/kotlin.zip

COPY --from=BUILDER /runner /runner
