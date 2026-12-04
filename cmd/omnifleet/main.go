// Command omnifleet validates the fleet's policy, renders its Omnigent agent bundles and host
// configuration, and places and starts delegated jobs on connected hosts.
package main

import (
	"context"
	"net/http"
	"os"
	"time"
)

// main is os.Exit around start, which the tests drive; the coverage gate leaves this file out.
func main() {
	os.Exit(start(context.Background(), os.Args[1:], env{
		getenv:  os.Getenv,
		stdout:  os.Stdout,
		stderr:  os.Stderr,
		http:    &http.Client{Timeout: 30 * time.Second},
		command: shellCommand,
	}))
}
