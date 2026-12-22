package main

import (
	"embed"
	"log"

	"gitgummy/internal/recent"
	"gitgummy/internal/session"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	recentStore := recent.NewStore("")
	gitService := NewGitService(recentStore, session.NewStore(""))

	app := application.New(application.Options{
		Name:        "GitGummy",
		Description: "GitGummy - Git Client",
		Services: []application.Service{
			application.NewService(gitService),
			application.NewService(&TerminalService{}),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	gitService.SetRecentMenu(setupMacMenu(app, recentStore))

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "GitGummy",
		Width:  1200,
		Height: 760,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(15, 17, 23),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
