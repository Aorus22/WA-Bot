package cli

import (
	"fmt"

	"wa-bot/internal/bootstrap"
	"wa-bot/internal/platform/logging"
)

// Serve starts the backend HTTP and WebSocket server.
func Serve() {
	logging.TeeOutputToFile()
	app, err := bootstrap.Boot()
	if err != nil {
		panic(err)
	}
	if err := app.Start(); err != nil {
		panic(err)
	}
	fmt.Println("Application stopped gracefully")
}
