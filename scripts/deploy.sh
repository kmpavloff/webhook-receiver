#!/usr/bin/env sh
set -eu

OVERLAY="${OVERLAY:-k8s/overlays/microk8s}"
NAMESPACE="${NAMESPACE:-webhook-receiver}"
DEPLOYMENT="${DEPLOYMENT:-webhook-receiver}"

kubectl apply -k "${OVERLAY}"
kubectl -n "${NAMESPACE}" rollout status "deployment/${DEPLOYMENT}"
kubectl -n "${NAMESPACE}" get deployment,svc,ingress,certificate,pod
