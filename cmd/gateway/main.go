package main

import (
	"vyshbuild/internal/api"
	"vyshbuild/internal/gateway"
)

func main() {
	handler := gateway.New(api.Env("STORE_URL", "http://store:8081"), api.Env("ANALYZE_URL", "http://analyze:8082"))
	api.Serve(api.Env("ADDR", ":8080"), handler)
}
