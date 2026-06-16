#!/usr/bin/env sh
set -eu

REGISTRY="${REGISTRY:-192.168.1.201:32000}"
IMAGE_NAME="${IMAGE_NAME:-webhook-receiver}"
IMAGE_TAG="${IMAGE_TAG:-latest}"
IMAGE="${REGISTRY}/${IMAGE_NAME}:${IMAGE_TAG}"

docker build -t "${IMAGE_NAME}:${IMAGE_TAG}" -t "${IMAGE}" .
docker push "${IMAGE}"

printf 'Pushed %s\n' "${IMAGE}"
