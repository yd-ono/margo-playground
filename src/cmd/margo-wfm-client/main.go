// margo-wfm-client is the device-side Margo Workload Fleet Management Client.
package main

import (
	"flag"
	"log"

	"github.com/margo-demo/margo/internal/client"
)

func main() {
	cfg := flag.String("config", "/etc/margo/client.yaml", "client configuration")
	flag.Parse()
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	client.New(*cfg).Run()
}
