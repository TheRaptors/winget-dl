package main

import (
	"os"

	"winget-dl/internal/app"
)

func main() {
	os.Exit(app.Run(os.Args[1:]))
}
