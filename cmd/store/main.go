package main

import (
	"vyshbuild/internal/api"
	"vyshbuild/internal/store"
)

func main() {
	api.Serve(api.Env("ADDR", ":8081"), store.New(api.Env("DATA_DIR", "/data")))
}
