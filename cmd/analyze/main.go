package main

import (
	"vyshbuild/internal/analyze"
	"vyshbuild/internal/api"
)

func main() {
	handler := analyze.New(api.Env("DATA_DIR", "/data"), api.Env("STORE_URL", "http://store:8081"))
	api.Serve(api.Env("ADDR", ":8082"), handler)
}
