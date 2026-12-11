package instrumentation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
)

// newResource returns the resource shared by all providers. It sets
// service.name to [defaultServiceName] and adds the telemetry SDK attributes;
// OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES override them.
func newResource(ctx context.Context) (*resource.Resource, error) {
	res, err := resource.New(ctx,
		resource.WithTelemetrySDK(),
		resource.WithAttributes(semconv.ServiceName(defaultServiceName())),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, fmt.Errorf("new resource: %w", err)
	}
	return res, err
}

// defaultServiceName returns "unknown_service:" followed by the executable
// name, as the OpenTelemetry specification recommends.
func defaultServiceName() string {
	return "unknown_service:" + filepath.Base(os.Args[0])
}

// Exporter selects where a provider exports its telemetry.
type Exporter int

const (
	// ExporterNone exports nothing. It is the zero value.
	ExporterNone Exporter = iota
	// ExporterOTLP exports over OTLP; see [ExporterProtocol].
	ExporterOTLP
)

// ParseExporter parses an [Exporter] as used by OTEL_{LOGS,TRACES,METRICS}_EXPORTER.
// "otlp" selects [ExporterOTLP]; anything else selects [ExporterNone].
func ParseExporter(s string) Exporter {
	switch s {
	case "otlp":
		return ExporterOTLP
	default:
		return ExporterNone
	}
}

// ExporterProtocol selects the transport of an [ExporterOTLP] exporter.
type ExporterProtocol int

const (
	// ExporterProtocolGRPC exports over gRPC. It is the zero value.
	ExporterProtocolGRPC ExporterProtocol = iota
	// ExporterProtocolHTTP exports protobuf over HTTP.
	ExporterProtocolHTTP
)

// ParseExporterProtocol parses an [ExporterProtocol] as used by
// OTEL_EXPORTER_OTLP_PROTOCOL. "http/protobuf" and its alias "http" select
// [ExporterProtocolHTTP]; anything else, including "http/json" which is not
// supported, selects [ExporterProtocolGRPC].
func ParseExporterProtocol(s string) ExporterProtocol {
	switch s {
	case "http/protobuf", "http":
		return ExporterProtocolHTTP
	default:
		return ExporterProtocolGRPC
	}
}
