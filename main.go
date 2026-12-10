package main

import (
	"errors"
	"log"
	"os"
	"xo/cmd"

	"github.com/honeycombio/honeycomb-opentelemetry-go"
	"github.com/honeycombio/otel-config-go/otelconfig"
)

func main() {
	// Setup Tracing
	if os.Getenv("HONEYCOMB_API_KEY") != "" {
		bsp := honeycomb.NewBaggageSpanProcessor()

		// use honeycomb distro to setup OpenTelemetry SDK
		otelShutdown, err := otelconfig.ConfigureOpenTelemetry(
			otelconfig.WithSpanProcessor(bsp),
		)
		if err != nil {
			log.Fatalf("error setting up OTel SDK - %e", err)
		}
		defer otelShutdown()
	}

	// Run application
	err := cmd.Execute()
	if err != nil {
		var coded interface{ ExitCode() int }
		if errors.As(err, &coded) {
			os.Exit(coded.ExitCode())
		}
		os.Exit(1)
	}
}
