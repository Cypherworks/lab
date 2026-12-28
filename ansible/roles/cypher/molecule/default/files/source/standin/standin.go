// Package standin is what the five programs share.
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

// Settings are the ones that a stand-in uses. It ignores the rest.
type Settings struct {
	Timezone  string
	Listen    string
	Approvals struct{ Listen string }
}

// Read opens the settings file as the real programs do.
func Read() Settings {
	if len(os.Args) != 3 || os.Args[1] != "--settings" {
		log.Fatal("usage: --settings FILE")
	}
	content, err := os.ReadFile(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	var settings Settings
	if err := json.Unmarshal(content, &settings); err != nil {
		log.Fatal("the settings aren't JSON")
	}
	if _, err := time.LoadLocation(settings.Timezone); err != nil {
		log.Fatal(err)
	}
	return settings
}

// Run waits for a signal, listening where the settings say, if they do.
func Run() {
	settings := Read()
	if address := settings.Listen + settings.Approvals.Listen; address != "" {
		if _, err := net.Listen("tcp", address); err != nil {
			log.Fatal(err)
		}
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM)
	<-stop
}
