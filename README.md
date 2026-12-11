# Microdoze

Microdoze is a small Go library of building blocks for microservices. It
currently ships the `instrumentation` package, which sets up OpenTelemetry
logging, tracing and metrics from environment variables with a single call.

## Installation

```sh
go get github.com/flohansen/microdoze
```

## Instrumentation

`instrumentation.New` reads the configuration from the environment, creates a
logger, tracer and meter provider for each signal that has an exporter
configured, and registers them as the global OpenTelemetry providers. It
returns a shutdown function that flushes and stops all created providers.

```go
package main

import (
	"context"

	"github.com/flohansen/microdoze/instrumentation"
)

func main() {
	ctx := context.Background()

	shutdown, err := instrumentation.New(ctx)
	if err != nil {
		panic(err)
	}
	defer shutdown(context.WithoutCancel(ctx))

	// ...
}
```

Behaviour worth knowing:

- A signal whose exporter is `none` (the default) gets no provider, and the
  global OpenTelemetry provider for it stays unchanged.
- If creating one provider fails, the providers created before it are shut
  down, and `New` returns the error.
- The shutdown function stops all providers at the same time, gives each one up
  to 5 seconds, and returns all errors joined together.

### Using the providers directly

Each provider can also be created on its own, without changing the global
providers:

```go
cfg := instrumentation.NewTracerProviderConfig(instrumentation.WithFromEnv())
tp, err := instrumentation.NewTracerProvider(ctx, cfg)
```

`NewLoggerProvider` and `NewMeterProvider` work the same way with
`NewLoggerProviderConfig` and `NewMeterProviderConfig`. You can also fill in
the config structs yourself:

```go
mp, err := instrumentation.NewMeterProvider(ctx, &instrumentation.MeterProviderConfig{
	Exporter: instrumentation.ExporterOTLP,
	Protocol: instrumentation.ExporterProtocolHTTP,
})
```

### Resource

Every provider is created with a resource that contains:

- the telemetry SDK attributes,
- `service.name`, which defaults to `unknown_service:<binary name>`,
- any attributes from `OTEL_SERVICE_NAME` and `OTEL_RESOURCE_ATTRIBUTES`, which
  take precedence over the default.

## Environment

Configuration uses the standard
[OpenTelemetry environment variables](https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/).

| Name | Default | Values | Description |
| ---- | ------- | ------ | ----------- |
| `OTEL_LOGS_EXPORTER` | `none` | `none`, `otlp` | Defines the log exporter type. |
| `OTEL_TRACES_EXPORTER` | `none` | `none`, `otlp` | Defines the trace exporter type. |
| `OTEL_METRICS_EXPORTER` | `none` | `none`, `otlp` | Defines the metric exporter type. |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `grpc` | `grpc`, `http/protobuf` | Defines the OTLP protocol for all signals. |
| `OTEL_EXPORTER_OTLP_LOGS_PROTOCOL` | `OTEL_EXPORTER_OTLP_PROTOCOL` | `grpc`, `http/protobuf` | Overrides the OTLP protocol for logs. |
| `OTEL_EXPORTER_OTLP_TRACES_PROTOCOL` | `OTEL_EXPORTER_OTLP_PROTOCOL` | `grpc`, `http/protobuf` | Overrides the OTLP protocol for traces. |
| `OTEL_EXPORTER_OTLP_METRICS_PROTOCOL` | `OTEL_EXPORTER_OTLP_PROTOCOL` | `grpc`, `http/protobuf` | Overrides the OTLP protocol for metrics. |

Unknown values fall back to the default. `http` is accepted as an alias for
`http/protobuf`; `http/json` is not supported and falls back to `grpc`.

> **Note:** The OpenTelemetry specification defaults the `OTEL_*_EXPORTER`
> variables to `otlp`. This library defaults them to `none`, so nothing is
> exported unless you opt in.

The OTLP exporters also read the other standard variables, such as
`OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_HEADERS` and their
signal-specific variants (for example `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`).
See the [OpenTelemetry exporter configuration](https://opentelemetry.io/docs/specs/otel/protocol/exporter/)
for the full list.

### Example

Send all three signals to a local OpenTelemetry Collector over gRPC:

```sh
export OTEL_SERVICE_NAME=my-service
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
export OTEL_LOGS_EXPORTER=otlp
export OTEL_TRACES_EXPORTER=otlp
export OTEL_METRICS_EXPORTER=otlp
```
