package main

import (
	"ygg-mumble-win/internal/app"
)

func main() {
	ctrl := app.NewController(platformHooks())
	runUI(ctrl)
}
