#!/usr/bin/env bash
set -eu

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" &>/dev/null && cd ../ && pwd)"
export PATH="${ROOT}/bin:${PATH}"
cd "${ROOT}"
buf generate

