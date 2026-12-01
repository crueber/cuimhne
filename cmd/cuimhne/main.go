package main

import (
	_ "embed"
	"io/fs"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"github.com/crueber/cuimhne/frontend"
	"github.com/crueber/cuimhne/internal/app"
)

//go:embed icon.png
var appIcon []byte

func main() {
	distFS, err := fs.Sub(frontend.Dist, "dist")
	if err != nil {
		log.Fatalf("load embedded frontend assets: %v", err)
	}

	cuimhneApp := app.New("")

	err = wails.Run(&options.App{
		Title:     "Cuimhne — Activity Atlas",
		Width:     1280,
		Height:    800,
		MinWidth:  800,
		MinHeight: 600,
		BackgroundColour: &options.RGBA{
			R: 15,
			G: 17,
			B: 23,
			A: 255,
		},
		AssetServer: &assetserver.Options{
			Assets: distFS,
		},
		Mac: &mac.Options{
			About: &mac.AboutInfo{
				Title:   "Cuimhne",
				Message: "Local-first, encrypted Signal chat history viewer and archiver.",
				Icon:    appIcon,
			},
		},
		Windows: &windows.Options{
			Theme: windows.Dark,
		},
		Linux: &linux.Options{
			Icon:        appIcon,
			ProgramName: "cuimhne",
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "io.github.crueber.cuimhne.singleinstance",
		},
		OnStartup:  cuimhneApp.Startup,
		OnShutdown: cuimhneApp.Shutdown,
		Bind: []any{
			app.NewIPCFacade(cuimhneApp),
		},
	})
	if err != nil {
		log.Fatalf("run wails application: %v", err)
	}
}
