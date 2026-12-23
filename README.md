<div align="center">

# CARS

![License][license-badge]
![Build][build-badge]
![Go][go-version-badge]
![Version][release-version-badge]

Cars is an **Compile And Run Sandbox**.

</div>


<p align="center">
	<img src="./assets/simple-design.svg" alt="Size Limit CLI" width="1080">
</p>

## What?

Cars is a Sandbox environment which allows the execution of untrusted code in a fixed time frame, fixed memory
allocation
based on a selected programming language with optional expected output. The gRPC API queues submissions;
the loader executes them in Docker and records the result. Staging and production require the
[gVisor](https://gvisor.dev/) runtime on the Docker daemon.

## Documentation

* [Setup Guide (Running locally, Development)](./docs/RUNNING_LOCALLY.md)
* [API Endpoints (Compiling, Templates, Languages)](./docs/ENDPOINTS.md)

## Supported Queues

* Nsq (https://nsq.io/)
* AWS SQS (https://aws.amazon.com/sqs/)

## Supported File Systems

* Local file system (development)
* AWS S3 Bucket (https://aws.amazon.com/s3/)

## Supported Programming Languages

| Language | Version      | Url                          | Time | Memory |
|----------|--------------|------------------------------|------|--------|
| C        | GCC 16.2.0   | https://gcc.gnu.org          | ✅️   | ✅️     |
| C++      | GCC 16.2.0   | https://gcc.gnu.org          | ✅️   | ✅️     |
| C#       | .NET 11.0    | https://dotnet.microsoft.com | ✅️   | ✅️     |
| F#       | .NET 11.0    | https://dotnet.microsoft.com | ✅️   | ✅️     |
| Java     | OpenJDK 27   | https://adoptium.net         | ✅️   | ✅️     |
| Kotlin   | 2.5.0        | https://kotlinlang.org/      | ✅️   | ✅️     |
| Scala    | 3.10.1       | https://www.scala-lang.org/  | ✅️   | ✅️     |
| Node.js  | 26.15.1      | https://nodejs.org           | ✅️   | ✅️     |
| Python 2 | 2.7 (legacy) | https://pypy.org             | ✅️   | ✅️     |
| Python 3 | 3.11         | https://pypy.org             | ✅️   | ✅️     |
| Go       | 1.27.5       | https://go.dev               | ✅️   | ✅️     |
| Ruby     | 4.0.10       | https://ruby-lang.org        | ✅️   | ✅️     |
| Rust     | 1.100.1      | https://rust-lang.org        | ✅️   | ✅️     |
| PHP      | 8.6.1        | https://www.php.net/         | ✅️   | ✅️     |

Python 2 is retained for compatibility. Its interpreter and base OS no longer receive security updates.

## gVisor (https://gvisor.dev/)

gVisor is an application kernel, written in Go, that implements a substantial portion of the Linux system call
interface. It provides an additional layer of isolation between running applications and the host operating system.


[license-badge]: https://img.shields.io/github/license/stephen-slm/cars?style=flat-square
[go-version-badge]: https://img.shields.io/github/go-mod/go-version/stephen-slm/cars?style=flat-square
[build-badge]: https://img.shields.io/github/actions/workflow/status/stephen-slm/cars/go.yml?branch=main&style=flat-square
[release-version-badge]: https://img.shields.io/github/v/release/stephen-slm/cars?style=flat-square
