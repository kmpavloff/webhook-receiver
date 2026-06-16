# Webhook Receiver

Минимальное Go-приложение для тестирования webhook.

## Endpoints

- `POST /api/webhook/.../success` возвращает `200 OK`.
- `POST /api/webhook/.../fail` возвращает `500`.
- `/ui` показывает список принятых запросов с поиском по заголовкам и телу.
- `GET /api/requests?q=...&page=1&page_size=25` возвращает сохраненные запросы с пагинацией.
- `GET /healthz` используется для Kubernetes probes.

Каждый webhook сохраняется в SQLite: время приема, метод, path, query, все заголовки, тело запроса, код и тело ответа. База хранится в `/data/webhooks.db`; в Kubernetes этот каталог смонтирован как `emptyDir`, поэтому данные очищаются при пересоздании pod.

## Локальный запуск

```bash
go mod download
go run .
```

Проверка:

```bash
curl -i -X POST http://localhost:8080/api/webhook/test/success \
  -H 'X-WH-Request-Id: 550e8400-e29b-41d4-a716-446655440000' \
  -H 'X-HW-webhook-time: 2026-06-04T12:00:00Z' \
  -d '{"event":"created"}'

curl -i -X POST http://localhost:8080/api/webhook/test/fail -d '{"event":"failed"}'
```

## Docker

```bash
docker build -t webhook-receiver:latest .
docker run --rm -p 8080:8080 webhook-receiver:latest
```

Сборка и push в registry кластера:

```bash
./scripts/build-and-push.sh
```

Скрипт пушит образ `192.168.1.201:32000/webhook-receiver:latest`.

## MicroK8s + kustomize

Overlay `k8s/overlays/microk8s` использует образ `localhost:32000/webhook-receiver:latest`, потому что внутри кластера registry доступен как `localhost:32000`.

```bash
./scripts/build-and-push.sh
microk8s kubectl apply -k k8s/overlays/microk8s
```

Ingress настроен на `https://webhook-receiver.4qube.ru/ui` и TLS через cert-manager cluster issuer `lets-encrypt`.

Деплой через скрипт:

```bash
./scripts/deploy.sh
```
