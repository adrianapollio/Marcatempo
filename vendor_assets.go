package main

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed web/vendor
var vendorAssets embed.FS

func vendorAssetsHandler() http.Handler {
	assets, err := fs.Sub(vendorAssets, "web/vendor")
	if err != nil {
		panic(err)
	}
	return http.StripPrefix("/vendor/", http.FileServer(http.FS(assets)))
}
