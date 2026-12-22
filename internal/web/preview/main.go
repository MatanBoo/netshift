//go:build preview

package main

import (
	"log"
	"net/http"

	"github.com/MatanBoo/netshift/internal/web"
)

func main() {
	addr := "127.0.0.1:8080"
	ctrl := web.NewDemoController()
	log.Printf("netshift UI preview on http://%s", addr)
	log.Fatal(http.ListenAndServe(addr, web.Handler(ctrl, web.DemoWebConfig())))
}
