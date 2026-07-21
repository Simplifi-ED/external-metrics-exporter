FROM golang:1.26 AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/external-metrics-exporter ./cmd/external-metrics-exporter

FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app
COPY --from=builder /out/external-metrics-exporter /usr/local/bin/external-metrics-exporter
COPY config.example.yaml /app/config.example.yaml

EXPOSE 8080 9090
ENTRYPOINT ["/usr/local/bin/external-metrics-exporter"]
CMD ["-config", "/app/config.example.yaml"]
