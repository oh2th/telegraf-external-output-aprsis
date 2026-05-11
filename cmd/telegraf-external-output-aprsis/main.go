package main

import (
	"flag"
	"fmt"
	"os"

	_ "github.com/oh2th/telegraf-external-output-aprsis/plugins/outputs/aprsis"

	"github.com/influxdata/telegraf/plugins/common/shim"
)

var configFile = flag.String("config", "", "path to the config file for this plugin")

func main() {
	flag.Parse()

	shimLayer := shim.New()
	if err := shimLayer.LoadConfig(configFile); err != nil {
		fmt.Fprintf(os.Stderr, "Err loading output: %s\n", err)
		os.Exit(1)
	}

	if err := shimLayer.Run(shim.PollIntervalDisabled); err != nil {
		fmt.Fprintf(os.Stderr, "Err: %s\n", err)
		os.Exit(1)
	}
}
