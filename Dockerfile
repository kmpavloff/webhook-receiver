FROM golang:1.26-alpine AS build

WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/webhook-receiver .

FROM alpine:3.22

RUN addgroup -S app && adduser -S -G app app
WORKDIR /app
COPY --from=build /out/webhook-receiver /app/webhook-receiver
RUN mkdir -p /data && chown -R app:app /data /app

USER app
EXPOSE 8080
ENV ADDR=:8080
ENV DB_PATH=/data/webhooks.db

ENTRYPOINT ["/app/webhook-receiver"]
