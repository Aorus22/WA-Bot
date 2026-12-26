package main

import (
	"os"

	"wa-bot/internal/cli"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "storage":
			os.Exit(cli.Storage(os.Args[2:]))
		case "backup":
			os.Exit(cli.Backup(os.Args[2:]))
		}
	}
	cli.Serve()
}
