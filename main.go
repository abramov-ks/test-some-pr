package main

import (
	"context"
	"fmt"
	"time"

	"go.avito.ru/gl/logger/v3"
	"go.avito.ru/gl/tracingsdk"
	tracingcfg "go.avito.ru/gl/tracingsdk/config"
	tracing "go.avito.ru/gl/tracingsdk/tracewrap"
)

//TIP <p>To run your code, right-click the code and select <b>Run</b>.</p> <p>Alternatively, click
// the <icon src="AllIcons.Actions.Execute"/> icon in the gutter and select the <b>Run</b> menu item from here.</p>

func main() {
	ctx := context.Background()

	log, err := logger.New()
	if err != nil {
		fmt.Println(err.Error())
		return
	}
	defer log.Flush(5 * time.Second)

	tracerCloser, err := tracing.Init(
		tracing.WithLogger(ctx, log),
		tracingcfg.Sampler(tracingsdk.NewConstSampler(true)),
	)
	if err != nil {
		log.Error(ctx)
	}

	defer tracerCloser.Close()

}
