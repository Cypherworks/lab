// Package standin is what the four programs share.
package standin

import (
	"encoding/json"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Read opens the settings file as the real programs do.
func Read() {
	if len(os.Args) != 3 || os.Args[1] != "--settings" {
		log.Fatal("usage: --settings FILE")
	}
	content, err := os.ReadFile(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	var settings struct{ Timezone string }
	if err := json.Unmarshal(content, &settings); err != nil {
		log.Fatal("the settings aren't JSON")
	}
	if _, err := time.LoadLocation(settings.Timezone); err != nil {
		log.Fatal(err)
	}
}

// Run waits for a signal, listening if there's an address.
func Run(address string) {
	Read()
	if address != "" {
		if _, err := net.Listen("tcp", address); err != nil {
			log.Fatal(err)
		}
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM)
	<-stop
}
