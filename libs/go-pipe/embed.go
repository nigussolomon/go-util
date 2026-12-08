package gopipe

import (
	"embed"
	"io/fs"
)

// webuiAssets holds the pre-built React SPA. The assets are committed to the repo,
// so building go-pipe never requires Node or a network connection.
//
//go:embed webui/*
var webuiAssets embed.FS

// webuiSub is the embedded FS rooted at webui/, making file-server paths relative.
var webuiSub = func() fs.FS {
	sub, err := fs.Sub(webuiAssets, "webui")
	if err != nil {
		panic("go-pipe: embedded webui is missing")
	}
	return sub
}()

// webuiIndex is the SPA shell served for client-side routes.
var webuiIndex = func() []byte {
	b, err := fs.ReadFile(webuiSub, "index.html")
	if err != nil {
		return nil
	}
	return b
}()
