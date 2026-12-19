package gobot

import (
	"embed"
	"io/fs"
)

// webuiAssets holds the pre-built React SPA. The output is committed so
// building go-bot never requires Node or a network connection.
//
//go:embed webui/*
var webuiAssets embed.FS

var webuiSub = func() fs.FS {
	sub, err := fs.Sub(webuiAssets, "webui")
	if err != nil {
		panic("gobot: embedded webui is missing")
	}
	return sub
}()

var webuiIndex = func() []byte {
	b, err := fs.ReadFile(webuiSub, "index.html")
	if err != nil {
		return nil
	}
	return b
}()
